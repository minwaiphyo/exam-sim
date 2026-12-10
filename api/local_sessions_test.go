package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/minwaiphyo/exam-sim/api/db"
)

// Each test gets its own schema, never the application's account tables.
func isolatedTestDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("EXAMSIM_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("Set EXAMSIM_TEST_DATABASE_URL to run PostgreSQL session tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := pgx.Identifier{"auth_test_" + strconv.FormatInt(time.Now().UnixNano(), 10)}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func authTestDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := isolatedTestDatabase(t)
	migrateTestDatabase(t, pool)
	return pool
}

func migrateTestDatabase(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	conn := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer conn.Close()
	if err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
}

func authRequest(a localAuth, method, path, body string, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	a.registerRoutes(mux)
	request := httptest.NewRequest(method, "http://example.test"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		request.AddCookie(cookie)
	}
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	response := httptest.NewRecorder()
	http.NewCrossOriginProtection().Handler(mux).ServeHTTP(response, request)
	return response
}

func createAuthTestAccount(t *testing.T, a localAuth, email string) string {
	t.Helper()
	// Random credentials are synthetic and only exist in this test's schema.
	body, err := json.Marshal(credentials{Email: email, Password: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	a, code := captureVerificationEmail(a)
	response := authRequest(a, "POST", "/api/auth/signup", string(body), nil, "")
	if response.Code != http.StatusCreated {
		t.Fatalf("signup: %d %s", response.Code, response.Body.String())
	}
	confirmAuthTestEmail(t, a, string(body), *code)
	return string(body)
}

func captureVerificationEmail(a localAuth) (localAuth, *string) {
	var code string
	a.verification = verificationEmail{
		key: []byte("temporary auth test verification key"),
		send: func(_ context.Context, _, _, body string) error {
			_, tail, _ := strings.Cut(body, "Your verification code is ")
			code, _, _ = strings.Cut(tail, ".")
			return nil
		},
	}
	return a, &code
}

func confirmAuthTestEmail(t *testing.T, a localAuth, body, code string) {
	t.Helper()
	response := authRequest(a, "POST", "/api/auth/verify-email", verificationTestBody(t, body, code), nil, "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("verify email: %d %s", response.Code, response.Body.String())
	}
}

func verificationTestBody(t *testing.T, body, code string) string {
	t.Helper()
	var request map[string]string
	if err := json.Unmarshal([]byte(body), &request); err != nil {
		t.Fatal(err)
	}
	request["code"] = code
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func loginAuthTestAccount(t *testing.T, a localAuth, body string, oldCookie *http.Cookie) *http.Cookie {
	t.Helper()
	response := authRequest(a, "POST", "/api/auth/login", body, oldCookie, "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("login: %d %s", response.Code, response.Body.String())
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected one session cookie, got %d", len(cookies))
	}
	return cookies[0]
}

func TestSessionLifecycle(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	body := createAuthTestAccount(t, a, "student@example.test")
	cookie := loginAuthTestAccount(t, a, body, nil)
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.MaxAge != 28800 || cookie.Secure {
		t.Fatal("incorrect local-development cookie attributes")
	}
	if len(cookie.Value) != 64 || time.Until(cookie.Expires) < 7*time.Hour {
		t.Fatal("incorrect token or expiry")
	}
	var storedHash []byte
	if err := a.db.QueryRow(context.Background(), "SELECT token_hash FROM local_sessions").Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	expectedHash := sha256.Sum256([]byte(cookie.Value))
	if string(storedHash) != string(expectedHash[:]) {
		t.Fatal("database must store the token hash")
	}

	// A new handler instance can read the session: it does not live in Go memory.
	restarted := localAuth{db: a.db}
	response := authRequest(restarted, "GET", "/api/me?email=someone-else@example.test", "", cookie, "")
	if response.Code != http.StatusOK {
		t.Fatalf("me: %d", response.Code)
	}
	if strings.TrimSpace(response.Body.String()) != `{"email":"student@example.test"}` {
		t.Fatal("me must return the session's account only")
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("account responses must not be cached")
	}

	response = authRequest(a, "POST", "/api/auth/logout", "", cookie, "")
	if response.Code != http.StatusNoContent || response.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("logout must clear the cookie")
	}
	if authRequest(a, "GET", "/api/me", "", cookie, "").Code != http.StatusUnauthorized {
		t.Fatal("logged-out token must not be reusable")
	}
	if authRequest(a, "POST", "/api/auth/logout", "", cookie, "").Code != http.StatusNoContent {
		t.Fatal("repeated logout must be safe")
	}
}

func TestSessionExpiryAndMissingCookies(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	body := createAuthTestAccount(t, a, "student@example.test")
	cookie := loginAuthTestAccount(t, a, body, nil)
	if _, err := a.db.Exec(context.Background(), "UPDATE local_sessions SET expires_at = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	for _, value := range []*http.Cookie{nil, {Name: sessionCookieName, Value: "malformed"}, {Name: sessionCookieName, Value: strings.Repeat("a", 64)}, cookie} {
		response := authRequest(a, "GET", "/api/me", "", value, "")
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", response.Code)
		}
		if response.Result().Cookies()[0].MaxAge != -1 {
			t.Fatal("invalid session must clear the browser cookie")
		}
	}
}

func TestLoginRotatesOnlyThisBrowsersSession(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	body := createAuthTestAccount(t, a, "student@example.test")
	first := loginAuthTestAccount(t, a, body, nil)
	otherDevice := loginAuthTestAccount(t, a, body, nil)
	replacement := loginAuthTestAccount(t, a, body, first)
	if replacement.Value == first.Value {
		t.Fatal("login must issue a fresh token")
	}
	if authRequest(a, "GET", "/api/me", "", first, "").Code != 401 {
		t.Fatal("old browser token remains valid")
	}
	for _, cookie := range []*http.Cookie{replacement, otherDevice} {
		if authRequest(a, "GET", "/api/me", "", cookie, "").Code != 200 {
			t.Fatal("valid session was unexpectedly revoked")
		}
	}
}

func TestInvalidCredentialsDoNotCreateSessions(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	createAuthTestAccount(t, a, "student@example.test")
	body, _ := json.Marshal(credentials{Email: "student@example.test", Password: rand.Text()})
	response := authRequest(a, "POST", "/api/auth/login", string(body), nil, "")
	if response.Code != 401 || len(response.Result().Cookies()) != 0 {
		t.Fatal("invalid credentials created a session")
	}
	var count int
	if err := a.db.QueryRow(context.Background(), "SELECT count(*) FROM local_sessions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("invalid login wrote a session")
	}
}

func TestCrossOriginWritesAreRejected(t *testing.T) {
	a := localAuth{db: authTestDatabase(t)}
	for _, path := range []string{"/api/auth/signup", "/api/auth/login", "/api/auth/logout"} {
		if authRequest(a, "POST", path, `{}`, nil, "https://unrelated.example").Code != 403 {
			t.Fatalf("cross-origin write allowed: %s", path)
		}
	}
}

func TestSecureSessionCookie(t *testing.T) {
	a := localAuth{db: authTestDatabase(t), secureCookies: true}
	body := createAuthTestAccount(t, a, "student@example.test")
	if !loginAuthTestAccount(t, a, body, nil).Secure {
		t.Fatal("HTTPS deployments must get Secure cookies")
	}
}

func TestDatabaseFailureDoesNotClearSession(t *testing.T) {
	db := authTestDatabase(t)
	a := localAuth{db: db}
	body := createAuthTestAccount(t, a, "student@example.test")
	cookie := loginAuthTestAccount(t, a, body, nil)
	db.Close()
	response := authRequest(a, "GET", "/api/me", "", cookie, "")
	if response.Code != 503 || len(response.Result().Cookies()) != 0 {
		t.Fatal("database failure must not invalidate the browser's session")
	}
}
