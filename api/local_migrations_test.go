package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestMigrationsPreserveLegacyAuth(t *testing.T) {
	for _, state := range []struct {
		name        string
		hasSessions bool
	}{
		{name: "accounts only"},
		{name: "accounts and sessions", hasSessions: true},
	} {
		t.Run(state.name, func(t *testing.T) {
			ctx := context.Background()
			pool := isolatedTestDatabase(t)
			auth := localAuth{db: pool}
			loadLegacySchema(t, auth, "legacy_accounts.sql")
			input := credentials{Email: "legacy@example.test", Password: rand.Text()}
			salt := make([]byte, 16)
			if _, err := rand.Read(salt); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `
                INSERT INTO local_accounts (email, password_salt, password_hash)
                VALUES ($1, $2, $3)
            `, input.Email, salt, hashPassword(input.Password, salt)); err != nil {
				t.Fatal(err)
			}

			token := strings.Repeat("a", 64)
			if state.hasSessions {
				loadLegacySchema(t, auth, "legacy_sessions.sql")
				tokenHash := sha256.Sum256([]byte(token))
				if _, err := pool.Exec(ctx, `
                    INSERT INTO local_sessions (token_hash, account_email, expires_at)
                    VALUES ($1, $2, now() + interval '1 hour')
                `, tokenHash[:], input.Email); err != nil {
					t.Fatal(err)
				}
			}

			migrateTestDatabase(t, pool)
			body, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			if got := authRequest(auth, http.MethodPost, "/api/auth/login", string(body), nil, ""); got.Code != http.StatusForbidden {
				t.Fatalf("migrated email should require verification: %d %s", got.Code, got.Body)
			}
			if state.hasSessions {
				cookie := &http.Cookie{Name: sessionCookieName, Value: token}
				if got := authRequest(auth, http.MethodGet, "/api/me", "", cookie, ""); got.Code != http.StatusUnauthorized {
					t.Fatalf("unverified legacy session returned %d", got.Code)
				}
			}
			auth, code := captureVerificationEmail(auth)
			if got := authRequest(auth, http.MethodPost, "/api/auth/resend-verification", string(body), nil, ""); got.Code != http.StatusNoContent {
				t.Fatalf("resend for migrated account: %d %s", got.Code, got.Body)
			}
			confirmAuthTestEmail(t, auth, string(body), *code)
			if state.hasSessions {
				cookie := &http.Cookie{Name: sessionCookieName, Value: token}
				response := authRequest(auth, http.MethodGet, "/api/me", "", cookie, "")
				if response.Code != http.StatusOK {
					t.Fatalf("legacy session check returned %d: %s", response.Code, response.Body)
				}
			}

			// Reapplying migrations must leave the migrated account usable.
			migrateTestDatabase(t, pool)
			loginAuthTestAccount(t, auth, string(body), nil)
		})
	}
}

func loadLegacySchema(t *testing.T, auth localAuth, name string) {
	t.Helper()
	fixture, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.db.Exec(context.Background(), string(fixture)); err != nil {
		t.Fatal(err)
	}
}
