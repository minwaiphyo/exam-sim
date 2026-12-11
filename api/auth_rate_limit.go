package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

type authRatePolicy struct {
	scope         string
	maxRequests   int32
	windowSeconds int32
}

var (
	passwordChecksByEmail      = authRatePolicy{"password-email", 5, 15 * 60}
	passwordChecksByIP         = authRatePolicy{"password-ip", 120, 5 * 60}
	signupsByIP                = authRatePolicy{"signup-ip", 30, 15 * 60}
	verificationResendsByEmail = authRatePolicy{"verification-resend-email", 5, 60 * 60}
	recoveryRequestsByEmail    = authRatePolicy{"recovery-email", 8, 60 * 60}
	recoveryRequestsByIP       = authRatePolicy{"recovery-ip", 60, 15 * 60}
	passwordResetsByIP         = authRatePolicy{"reset-ip", 60, 15 * 60}
)

type authRateMetrics struct {
	mu        sync.Mutex
	throttled map[string]int
}

func (m *authRateMetrics) record(scope string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.throttled[scope]++
}

func (m *authRateMetrics) flush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for scope, count := range m.throttled {
		log.Printf("Auth rate limit: policy=%s throttled=%d", scope, count)
	}
	clear(m.throttled)
}

func (a localAuth) authRateKey(policy authRatePolicy, subject string) []byte {
	mac := hmac.New(sha256.New, a.verification.key)
	mac.Write([]byte("examsim-auth-rate-v1:" + policy.scope + ":"))
	mac.Write([]byte(subject))
	return mac.Sum(nil)
}

func (a localAuth) takeAuthRateLimit(ctx context.Context, q *dbgen.Queries, policy authRatePolicy, subject string) (pgtype.Timestamptz, int, error) {
	key := a.authRateKey(policy, subject)
	expires, err := q.ConsumeAuthRateLimit(ctx, dbgen.ConsumeAuthRateLimitParams{
		Scope: policy.scope, SubjectKey: key, MaxRequests: policy.maxRequests, WindowSeconds: policy.windowSeconds,
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		return expires, 0, err
	}
	retry, err := q.GetAuthRateLimitRetryAfter(ctx, dbgen.GetAuthRateLimitRetryAfterParams{
		Scope: policy.scope, SubjectKey: key,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// A concurrent successful password check may have cleared this window.
		retry, err = 1, nil
	}
	if err == nil {
		a.rateMetrics.record(policy.scope)
	}
	return expires, int(retry), err
}

func writeAuthRateLimit(w http.ResponseWriter, retry int) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Retry-After", strconv.Itoa(retry))
	http.Error(w, "Too many attempts. Try again later.", http.StatusTooManyRequests)
}

func (a localAuth) limitAuthIP(policy authRatePolicy, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := authClientIP(r, a.trustedAuthProxies)
		subject := ip.String()
		if ip.Is6() {
			subject = netip.PrefixFrom(ip, 64).Masked().String()
		}
		_, retry, err := a.takeAuthRateLimit(r.Context(), dbgen.New(a.db), policy, subject)
		switch {
		case err != nil:
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Authentication is temporarily unavailable. Try again.", http.StatusServiceUnavailable)
		case retry > 0:
			writeAuthRateLimit(w, retry)
		default:
			next(w, r)
		}
	}
}

func parseTrustedAuthProxies(value string) ([]netip.Prefix, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var proxies []netip.Prefix
	for _, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			ip, parseErr := netip.ParseAddr(entry)
			if parseErr != nil || ip.Zone() != "" {
				return nil, fmt.Errorf("invalid address or CIDR in EXAMSIM_TRUSTED_AUTH_PROXIES")
			}
			ip = ip.Unmap()
			prefix = netip.PrefixFrom(ip, ip.BitLen())
		}
		if prefix.Bits() == 0 || prefix.Addr().Is4In6() {
			return nil, fmt.Errorf("use specific IPv4 or IPv6 proxies in EXAMSIM_TRUSTED_AUTH_PROXIES")
		}
		proxies = append(proxies, prefix.Masked())
	}
	return proxies, nil
}

func authClientIP(r *http.Request, proxies []netip.Prefix) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	peer, _ := netip.ParseAddr(host)
	peer = peer.WithZone("").Unmap()
	if !isTrustedAuthProxy(peer, proxies) {
		return peer
	}

	// Walk right to left, skipping only configured proxies. A client can prepend
	// arbitrary values, so the first untrusted hop is the rate-limit identity.
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	if len(hops) > 32 {
		return peer
	}
	for i := len(hops) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil || ip.Zone() != "" {
			return peer
		}
		ip = ip.Unmap()
		if !isTrustedAuthProxy(ip, proxies) {
			return ip
		}
	}
	return peer
}

func isTrustedAuthProxy(ip netip.Addr, proxies []netip.Prefix) bool {
	for _, proxy := range proxies {
		if proxy.Contains(ip) {
			return true
		}
	}
	return false
}

func (a localAuth) runAuthRateMaintenance(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			workCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := dbgen.New(a.db).PruneExpiredAuthRateLimits(workCtx)
			cancel()
			if err != nil {
				log.Print("Could not prune expired auth rate limits")
			}
			a.rateMetrics.flush()
		}
	}
}
