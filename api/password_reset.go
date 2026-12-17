package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

func passwordResetOrigin(value string, secureCookies bool) (string, error) {
	origin, err := url.Parse(value)
	if err != nil || origin.Hostname() == "" || origin.User != nil ||
		(origin.Path != "" && origin.Path != "/") || origin.ForceQuery || origin.RawQuery != "" || origin.Fragment != "" {
		return "", errors.New("set EXAMSIM_PUBLIC_ORIGIN to the public frontend origin")
	}
	ip := net.ParseIP(origin.Hostname())
	local := origin.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
	if origin.Scheme != "https" && (origin.Scheme != "http" || secureCookies || !local) {
		return "", errors.New("use an HTTPS EXAMSIM_PUBLIC_ORIGIN outside local development")
	}
	return origin.Scheme + "://" + origin.Host, nil
}

func passwordResetToken(key, nonce []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("examsim-password-reset-v1:"))
	mac.Write(nonce)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a localAuth) forgotPassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Email string `json:"email"`
	}
	if !readAuthJSON(w, r, &input) {
		return
	}
	email, valid := normalizeAuthEmail(input.Email)
	if !valid {
		http.Error(w, "Enter a valid email address.", http.StatusBadRequest)
		return
	}

	// Keep a common response window and leave SMTP delivery to the durable worker.
	replyAt := time.Now().Add(200 * time.Millisecond)
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		http.Error(w, "Could not request a reset. Try again.", http.StatusServiceUnavailable)
		return
	}
	digest := sha256.Sum256([]byte(passwordResetToken(a.verification.key, nonce[:])))
	ctx := r.Context()
	q := dbgen.New(a.db)
	_, retry, err := a.takeAuthRateLimit(ctx, q, recoveryRequestsByEmail, email)
	if err == nil && retry == 0 {
		err = q.QueuePasswordReset(ctx, dbgen.QueuePasswordResetParams{
			Email: email, TokenDigest: digest[:], DeliveryNonce: nonce[:],
		})
	}

	timer := time.NewTimer(time.Until(replyAt))
	defer timer.Stop()
	select {
	case <-r.Context().Done():
		return
	case <-timer.C:
	}
	if err != nil {
		http.Error(w, "Could not request a reset. Try again.", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (a localAuth) resetPassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !readAuthJSON(w, r, &input) || !validateNewPassword(w, input.Password) {
		return
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(input.Token)
	if err != nil || len(decoded) != sha256.Size {
		http.Error(w, "This reset link is invalid or expired.", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	digest := sha256.Sum256([]byte(input.Token))
	reset, err := dbgen.New(a.db).FindUsablePasswordReset(ctx, digest[:])
	if err != nil {
		writePasswordResetError(w, err)
		return
	}

	account := reset.AccountID
	var salt [16]byte
	if _, err := rand.Read(salt[:]); err != nil {
		writePasswordResetError(w, err)
		return
	}
	passwordHash := hashPassword(input.Password, salt[:])
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		params := dbgen.ConsumePasswordResetParams{AccountID: account, TokenDigest: digest[:]}
		if _, err := q.LockAccountPasswordHash(ctx, account); err != nil {
			return err
		}
		count, err := q.ConsumePasswordReset(ctx, params)
		if err != nil {
			return err
		}
		if count == 0 {
			return pgx.ErrNoRows
		}
		if err := q.UpdateResetPassword(ctx, dbgen.UpdateResetPasswordParams{
			ID: account, PasswordHash: passwordHash, PasswordSalt: salt[:],
		}); err != nil {
			return err
		}
		if err := q.DeleteEmailVerificationCode(ctx, account); err != nil {
			return err
		}
		if err := q.DeleteAccountSessions(ctx, account); err != nil {
			return err
		}
		return q.ClearAuthRateLimit(ctx, dbgen.ClearAuthRateLimitParams{
			Scope: passwordChecksByEmail.scope, SubjectKey: a.authRateKey(passwordChecksByEmail, reset.Email),
		})
	})
	if err != nil {
		writePasswordResetError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writePasswordResetError(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "This reset link is invalid or expired.", http.StatusBadRequest)
		return
	}
	http.Error(w, "Could not reset your password. Try again.", http.StatusServiceUnavailable)
}

func (a localAuth) runPasswordResetWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			workCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
			if err := a.deliverPasswordReset(workCtx); err != nil {
				log.Print("Password reset mail delivery failed")
			}
			cancel()
		}
	}
}

func (a localAuth) deliverPasswordReset(ctx context.Context) error {
	q := dbgen.New(a.db)
	job, err := q.ClaimPasswordResetDelivery(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	link := a.publicOrigin + "/auth#reset=" + passwordResetToken(a.verification.key, job.DeliveryNonce)
	body := "Open this link to reset your ExamSim password:\r\n\r\n" + link +
		"\r\n\r\nThe link expires after 30 minutes. If you did not request this reset, you can ignore this message.\r\n"
	if err := a.verification.send(ctx, job.Email, "Reset your ExamSim password", body); err != nil {
		return err
	}
	return q.FinishPasswordResetDelivery(ctx, dbgen.FinishPasswordResetDeliveryParams{
		AccountID: job.AccountID, DeliveryNonce: job.DeliveryNonce,
	})
}
