package main

import (
	"context"
	"net/http"
	"os"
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
			pool := isolatedTestDatabase(t)
			auth := localAuth{db: pool}
			loadLegacySchema(t, auth, "legacy_accounts.sql")
			credentials := createAuthTestAccount(t, auth, "legacy@example.test")

			if state.hasSessions {
				loadLegacySchema(t, auth, "legacy_sessions.sql")
				cookie := loginAuthTestAccount(t, auth, credentials, nil)
				migrateTestDatabase(t, pool)
				response := authRequest(auth, http.MethodGet, "/api/me", "", cookie, "")
				if response.Code != http.StatusOK {
					t.Fatalf("legacy session check returned %d: %s", response.Code, response.Body)
				}
			} else {
				migrateTestDatabase(t, pool)
			}

			// Reapplying migrations must leave the migrated account usable.
			migrateTestDatabase(t, pool)
			loginAuthTestAccount(t, auth, credentials, nil)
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
