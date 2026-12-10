package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"testing"
)

func TestEmailVerificationLifecycle(t *testing.T) {
	a, code := captureVerificationEmail(localAuth{db: authTestDatabase(t)})
	email := "verification@example.test"
	body, err := json.Marshal(credentials{Email: email, Password: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	request := func(path, input string, expected int) {
		t.Helper()
		res := authRequest(a, http.MethodPost, "/api/auth/"+path, input, nil, "")
		if res.Code != expected {
			t.Fatalf("%s returned %d, want %d: %s", path, res.Code, expected, res.Body)
		}
	}
	updateChallenge := func(sql string) {
		t.Helper()
		if _, err := a.db.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}

	request("signup", string(body), http.StatusCreated)
	if len(*code) != 6 {
		t.Fatal("signup should send a six-digit code")
	}
	request("login", string(body), http.StatusForbidden)
	request("resend-verification", string(body), http.StatusTooManyRequests)
	wrong := "000000"
	if *code == wrong {
		wrong = "000001"
	}
	for range 5 {
		request("verify-email", verificationTestBody(t, string(body), wrong), http.StatusBadRequest)
	}
	request("verify-email", verificationTestBody(t, string(body), *code), http.StatusBadRequest)

	updateChallenge("UPDATE email_verification_codes SET resend_after = now() - interval '1 second'")
	request("resend-verification", string(body), http.StatusNoContent)
	updateChallenge("UPDATE email_verification_codes SET expires_at = now() - interval '1 second'")
	request("verify-email", verificationTestBody(t, string(body), *code), http.StatusBadRequest)

	updateChallenge("UPDATE email_verification_codes SET resend_after = now() - interval '1 second'")
	request("resend-verification", string(body), http.StatusNoContent)
	confirmAuthTestEmail(t, a, string(body), *code)
	request("verify-email", verificationTestBody(t, string(body), *code), http.StatusBadRequest)
	request("resend-verification", string(body), http.StatusConflict)
	loginAuthTestAccount(t, a, string(body), nil)
}
