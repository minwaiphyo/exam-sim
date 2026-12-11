package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

func TestAuthPasswordRateLimit(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	const email = "limit@example.test"
	correct := createAuthTestAccount(t, a, email)
	wrong, err := json.Marshal(credentials{Email: " LIMIT@EXAMPLE.TEST ", Password: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	verificationGuess := strings.TrimSuffix(string(wrong), "}") + `,"code":"123456"}`

	mux := http.NewServeMux()
	a.registerRoutes(mux)
	call := func(route, body string, attempt int, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/"+route, strings.NewReader(body))
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:5000", attempt)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s: got %d, want %d: %s", route, res.Code, want, res.Body)
		}
		return res
	}
	call("login", string(wrong), 1, http.StatusUnauthorized)
	call("login", correct, 1, http.StatusNoContent)
	call("login", string(wrong), 1, http.StatusUnauthorized)
	call("verify-email", verificationGuess, 2, http.StatusUnauthorized)
	call("resend-verification", string(wrong), 3, http.StatusUnauthorized)
	call("login", string(wrong), 4, http.StatusUnauthorized)
	call("login", string(wrong), 5, http.StatusUnauthorized)
	blocked := call("login", correct, 6, http.StatusTooManyRequests)
	if retry, err := strconv.Atoi(blocked.Header().Get("Retry-After")); err != nil || retry < 1 || retry > 900 {
		t.Fatalf("invalid Retry-After: %q", blocked.Header().Get("Retry-After"))
	}
	call("resend-verification", string(wrong), 7, http.StatusTooManyRequests)

	ctx := context.Background()
	if _, err := a.db.Exec(ctx, "UPDATE auth_rate_limits SET expires_at = now() - interval '1 second' WHERE scope = $1", passwordChecksByEmail.scope); err != nil {
		t.Fatal(err)
	}
	call("login", correct, 8, http.StatusNoContent)
}

func TestAuthRateLimitConcurrentRequests(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	ctx := context.Background()
	q := dbgen.New(a.db)
	policy := authRatePolicy{"concurrency-test", 5, 60}
	const requests = 20
	type result struct {
		retry int
		err   error
	}
	results := make(chan result, requests)
	for range requests {
		go func() {
			_, retry, err := a.takeAuthRateLimit(ctx, q, policy, "same-key")
			results <- result{retry, err}
		}()
	}
	allowed := 0
	for range requests {
		outcome := <-results
		if outcome.err != nil {
			t.Fatal(outcome.err)
		}
		if outcome.retry == 0 {
			allowed++
		}
	}
	if allowed != int(policy.maxRequests) {
		t.Fatalf("allowed %d concurrent requests, want %d", allowed, policy.maxRequests)
	}
	if _, err := a.db.Exec(ctx, "UPDATE auth_rate_limits SET expires_at = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	if err := q.PruneExpiredAuthRateLimits(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := a.db.QueryRow(ctx, "SELECT count(*) FROM auth_rate_limits").Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected expired counters to be pruned: count=%d, err=%v", count, err)
	}
}

func TestRecoveryRateLimitKeepsGenericResponse(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	ctx := context.Background()
	q := dbgen.New(a.db)
	const known = "recovery-limit@example.test"
	createAuthTestAccount(t, a, known)
	request := func(email string) *httptest.ResponseRecorder {
		t.Helper()
		res := authRequest(a, http.MethodPost, "/api/auth/forgot-password", fmt.Sprintf(`{"email":%q}`, email), nil, "")
		if res.Code != http.StatusAccepted || res.Header().Get("Retry-After") != "" {
			t.Fatalf("expected generic recovery confirmation, got %d: %s", res.Code, res.Body)
		}
		return res
	}
	normal := request("unknown@example.test").Body.String()
	for _, email := range []string{known, "unknown@example.test"} {
		for range recoveryRequestsByEmail.maxRequests - 1 {
			if _, _, err := a.takeAuthRateLimit(ctx, q, recoveryRequestsByEmail, email); err != nil {
				t.Fatal(err)
			}
		}
		if body := request(email).Body.String(); body != normal {
			t.Fatalf("recovery response changed after throttling: %q", body)
		}
	}
	var queued int
	if err := a.db.QueryRow(ctx, "SELECT count(*) FROM password_reset_requests").Scan(&queued); err != nil || queued != 1 {
		t.Fatalf("expected exactly one in-budget recovery email: count=%d, err=%v", queued, err)
	}
	if _, err := a.db.Exec(ctx, "DELETE FROM password_reset_requests"); err != nil {
		t.Fatal(err)
	}
	if body := request(known).Body.String(); body != normal {
		t.Fatalf("recovery response changed after throttling: %q", body)
	}
	if err := a.db.QueryRow(ctx, "SELECT count(*) FROM password_reset_requests").Scan(&queued); err != nil || queued != 0 {
		t.Fatalf("expected email at the cap to be suppressed: count=%d, err=%v", queued, err)
	}
}

func TestVerificationResendRateLimitPreservesExistingCode(t *testing.T) {
	ctx := context.Background()
	a, code := captureVerificationEmail(localAuth{db: authTestDatabase(t)})
	const email = "resend-limit@example.test"
	body, err := json.Marshal(credentials{Email: email, Password: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	res := authRequest(a, http.MethodPost, "/api/auth/signup", string(body), nil, "")
	if res.Code != http.StatusCreated || *code == "" {
		t.Fatalf("expected an initial verification code, got %d", res.Code)
	}
	firstCode := *code
	q := dbgen.New(a.db)
	for range verificationResendsByEmail.maxRequests {
		if _, retry, err := a.takeAuthRateLimit(ctx, q, verificationResendsByEmail, email); err != nil || retry != 0 {
			t.Fatalf("could not fill email quota: retry=%d, err=%v", retry, err)
		}
	}
	if _, err := a.db.Exec(ctx, "UPDATE email_verification_codes SET resend_after = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	res = authRequest(a, http.MethodPost, "/api/auth/resend-verification", string(body), nil, "")
	if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") == "" {
		t.Fatalf("expected the hourly limit to block resend: %d %s", res.Code, res.Body)
	}
	confirmAuthTestEmail(t, a, string(body), firstCode)
}

func TestAuthIPRateLimitUsesSharedIPv6Prefix(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	handler := a.limitAuthIP(authRatePolicy{"ip-test", 1, 60}, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	for _, tc := range []struct {
		ip   string
		want int
	}{
		{"2001:db8:1::1", http.StatusNoContent},
		{"2001:db8:1::2", http.StatusTooManyRequests},
		{"2001:db8:2::1", http.StatusNoContent},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
		r.RemoteAddr = "[" + tc.ip + "]:4000"
		r.Header.Set("X-Forwarded-For", tc.ip)
		res := httptest.NewRecorder()
		handler(res, r)
		if res.Code != tc.want {
			t.Fatalf("%s: got %d, want %d", tc.ip, res.Code, tc.want)
		}
	}
}

func TestAuthClientIP(t *testing.T) {
	proxies, err := parseTrustedAuthProxies("10.0.0.2, 10.0.0.8/30, 2001:db8:abcd::1")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, peer, forwarded, want string
	}{
		{"direct spoof", "192.0.2.8:55", "203.0.113.90", "192.0.2.8"},
		{"trusted chain", "10.0.0.2:55", "203.0.113.90, 192.0.2.8, 10.0.0.9", "192.0.2.8"},
		{"missing chain", "10.0.0.2:55", "", "10.0.0.2"},
		{"invalid last hop", "10.0.0.2:55", "192.0.2.8, invalid", "10.0.0.2"},
		{"mapped address", "[::ffff:192.0.2.8]:55", "", "192.0.2.8"},
		{"IPv6 proxy", "[2001:db8:abcd::1]:55", "2001:db8::42", "2001:db8::42"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
			r.RemoteAddr = tc.peer
			r.Header.Set("X-Forwarded-For", tc.forwarded)
			if got := authClientIP(r, proxies).String(); got != tc.want {
				t.Fatalf("client IP = %s, want %s", got, tc.want)
			}
		})
	}
	for _, value := range []string{"0.0.0.0/0", "::/0", "bad", "10.0.0.2,"} {
		if _, err := parseTrustedAuthProxies(value); err == nil {
			t.Errorf("accepted invalid trusted proxy %q", value)
		}
	}
}
