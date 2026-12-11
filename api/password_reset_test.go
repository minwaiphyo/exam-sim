package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

func TestPasswordResetLifecycle(t *testing.T) {
	ctx := context.Background()
	a := localAuth{db: authTestDatabase(t), publicOrigin: "http://127.0.0.1:5173"}
	email := "recovery@example.test"
	before := createAuthTestAccount(t, a, email)
	oldSession := loginAuthTestAccount(t, a, before, nil)
	secondSession := loginAuthTestAccount(t, a, before, nil)
	q := dbgen.New(a.db)
	account, err := q.GetLocalAccountCredentials(ctx, email)
	if err != nil {
		t.Fatal(err)
	}

	var mailBodies []string
	a.verification = verificationEmail{
		key: []byte("test reset key with sufficient length"),
		send: func(_ context.Context, to, subject, body string) error {
			if to != email || subject != "Reset your ExamSim password" {
				t.Fatalf("unexpected reset recipient or subject")
			}
			mailBodies = append(mailBodies, body)
			if len(mailBodies) == 1 {
				return errors.New("temporary SMTP error")
			}
			return nil
		},
	}
	post := func(route, body string, want int) {
		t.Helper()
		res := authRequest(a, http.MethodPost, "/api/auth/"+route, body, nil, "")
		if res.Code != want {
			t.Fatalf("%s returned %d, want %d: %s", route, res.Code, want, res.Body.String())
		}
	}
	post("forgot-password", `{"email":"unknown@example.test"}`, http.StatusAccepted)
	if err := a.deliverPasswordReset(ctx); err != nil || len(mailBodies) != 0 {
		t.Fatalf("unknown addresses must not queue email: %v", err)
	}
	post("forgot-password", `{"email":"RECOVERY@example.test"}`, http.StatusAccepted)
	post("forgot-password", `{"email":"recovery@example.test"}`, http.StatusAccepted)
	if err := a.deliverPasswordReset(ctx); err == nil {
		t.Fatal("expected the simulated SMTP error")
	}
	if err := a.deliverPasswordReset(ctx); err != nil || len(mailBodies) != 1 {
		t.Fatalf("retry should wait until due: %v", err)
	}
	if _, err := a.db.Exec(ctx, "UPDATE password_reset_requests SET next_delivery_at = clock_timestamp()"); err != nil {
		t.Fatal(err)
	}
	if err := a.deliverPasswordReset(ctx); err != nil || len(mailBodies) != 2 || mailBodies[0] != mailBodies[1] {
		t.Fatalf("retry should deliver the original reset link: %v", err)
	}
	marker := a.publicOrigin + "/auth#reset="
	_, tail, ok := strings.Cut(mailBodies[1], marker)
	if !ok {
		t.Fatal("email did not contain a link on the configured origin")
	}
	token, _, _ := strings.Cut(tail, "\r\n")
	if len(token) != 43 {
		t.Fatalf("unexpected reset token length: %d", len(token))
	}

	newPassword := rand.Text()
	body, err := json.Marshal(map[string]string{"token": token, "password": newPassword})
	if err != nil {
		t.Fatal(err)
	}
	for range passwordChecksByEmail.maxRequests {
		if _, retry, err := a.takeAuthRateLimit(ctx, q, passwordChecksByEmail, email); err != nil || retry != 0 {
			t.Fatalf("could not fill password check quota: retry=%d, err=%v", retry, err)
		}
	}
	post("login", before, http.StatusTooManyRequests)
	post("reset-password", string(body), http.StatusNoContent)
	post("reset-password", string(body), http.StatusBadRequest)
	post("login", before, http.StatusUnauthorized)

	after, err := q.GetLocalAccountCredentials(ctx, email)
	if err != nil || after.ID != account.ID {
		t.Fatalf("reset must preserve account ID: %v", err)
	}
	for _, cookie := range []*http.Cookie{oldSession, secondSession} {
		res := authRequest(a, http.MethodGet, "/api/me", "", cookie, "")
		if res.Code != http.StatusUnauthorized {
			t.Fatalf("old session returned %d", res.Code)
		}
	}
	credentialsJSON, err := json.Marshal(credentials{Email: email, Password: newPassword})
	if err != nil {
		t.Fatal(err)
	}
	loginAuthTestAccount(t, a, string(credentialsJSON), nil)

	post("forgot-password", `{"email":"recovery@example.test"}`, http.StatusAccepted)
	if err := a.deliverPasswordReset(ctx); err != nil || len(mailBodies) != 3 {
		t.Fatalf("could not deliver another reset link: %v", err)
	}
	_, tail, _ = strings.Cut(mailBodies[2], marker)
	expired, _, _ := strings.Cut(tail, "\r\n")
	if _, err := a.db.Exec(ctx, "UPDATE password_reset_requests SET expires_at = clock_timestamp() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	expiredBody, err := json.Marshal(map[string]string{"token": expired, "password": newPassword})
	if err != nil {
		t.Fatal(err)
	}
	post("reset-password", string(expiredBody), http.StatusBadRequest)
}

func TestPasswordResetOrigin(t *testing.T) {
	if got, err := passwordResetOrigin("http://127.0.0.1:5173/", false); err != nil || got != "http://127.0.0.1:5173" {
		t.Fatalf("local origin: %q, %v", got, err)
	}
	if got, err := passwordResetOrigin("https://examsim.example", true); err != nil || got != "https://examsim.example" {
		t.Fatalf("production origin: %q, %v", got, err)
	}
	for _, value := range []string{"http://examsim.example", "http://127.0.0.1:5173", "https://examsim.example/path", "https://examsim.example/?q=1"} {
		if _, err := passwordResetOrigin(value, true); err == nil {
			t.Errorf("accepted unsafe origin %q", value)
		}
	}
}
