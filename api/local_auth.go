package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"net/netip"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"

	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

type localAuth struct {
	db                 *pgxpool.Pool
	secureCookies      bool
	publicOrigin       string
	verification       verificationEmail
	trustedAuthProxies []netip.Prefix
	rateMetrics        *authRateMetrics
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (a localAuth) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/signup", a.limitAuthIP(signupsByIP, a.signup))
	mux.HandleFunc("POST /api/auth/login", a.limitAuthIP(passwordChecksByIP, a.login))
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("POST /api/auth/verify-email", a.limitAuthIP(passwordChecksByIP, a.verifyEmail))
	mux.HandleFunc("POST /api/auth/resend-verification", a.limitAuthIP(passwordChecksByIP, a.resendVerification))
	mux.HandleFunc("POST /api/auth/forgot-password", a.limitAuthIP(recoveryRequestsByIP, a.forgotPassword))
	mux.HandleFunc("POST /api/auth/reset-password", a.limitAuthIP(passwordResetsByIP, a.resetPassword))
	mux.HandleFunc("GET /api/me", a.me)
}

func readAuthJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "Expected one JSON object", http.StatusBadRequest)
		return false
	}
	return true
}

func readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var input credentials
	ok := readAuthJSON(w, r, &input) && validateCredentials(w, &input)
	return input, ok
}

func validateCredentials(w http.ResponseWriter, input *credentials) bool {
	email, valid := normalizeAuthEmail(input.Email)
	if !valid || len(input.Password) == 0 || len(input.Password) > 1024 {
		http.Error(w, "Invalid email or password", http.StatusBadRequest)
		return false
	}
	input.Email = email
	return true
}

func normalizeAuthEmail(value string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(value))
	address, err := mail.ParseAddress(email)
	return email, err == nil && address.Address == email && len(email) <= 254
}

func validateNewPassword(w http.ResponseWriter, password string) bool {
	if utf8.RuneCountInString(password) < 12 {
		http.Error(w, "Use at least 12 characters", http.StatusBadRequest)
		return false
	}
	if len(password) > 1024 {
		http.Error(w, "Password is too long", http.StatusBadRequest)
		return false
	}
	return true
}

func hashPassword(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}

func (a localAuth) signup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	input, ok := readCredentials(w, r)
	if !ok {
		return
	}
	if !validateNewPassword(w, input.Password) {
		return
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		http.Error(w, "Could not create account", http.StatusInternalServerError)
		return
	}

	ctx := r.Context()
	passwordHash := hashPassword(input.Password, salt)
	var code string
	var exists bool
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		accountID, err := q.CreateLocalAccount(ctx, dbgen.CreateLocalAccountParams{
			Email: input.Email, PasswordSalt: salt, PasswordHash: passwordHash,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			exists = true
			return nil
		}
		if err != nil {
			return err
		}
		code, err = a.issueVerificationCode(ctx, q, accountID)
		return err
	})
	if err != nil {
		http.Error(w, "Could not create account", http.StatusInternalServerError)
		return
	}
	if exists {
		http.Error(w, "An account already exists. Sign in to continue.", http.StatusConflict)
		return
	}
	a.sendVerificationCode(w, r, input.Email, code, http.StatusCreated)
}

func (a localAuth) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	input, ok := readCredentials(w, r)
	if !ok {
		return
	}

	account, ok := a.checkCredentials(w, r, input)
	if !ok {
		return
	}
	if !account.EmailVerifiedAt.Valid {
		writeDashboardError(w, http.StatusForbidden, "email_unverified", "Verify your email before signing in.")
		return
	}
	err := a.createSession(w, r, account.ID, account.PasswordHash)
	if errors.Is(err, errPasswordChanged) {
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "Could not start your session. Please try again.", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a localAuth) checkCredentials(w http.ResponseWriter, r *http.Request, input credentials) (dbgen.GetLocalAccountCredentialsRow, bool) {
	ctx := r.Context()
	q := dbgen.New(a.db)
	window, retry, err := a.takeAuthRateLimit(ctx, q, passwordChecksByEmail, input.Email)
	if err != nil {
		http.Error(w, "Authentication is temporarily unavailable. Try again.", http.StatusServiceUnavailable)
		return dbgen.GetLocalAccountCredentialsRow{}, false
	}
	if retry > 0 {
		writeAuthRateLimit(w, retry)
		return dbgen.GetLocalAccountCredentialsRow{}, false
	}
	account, err := q.GetLocalAccountCredentials(ctx, input.Email)

	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return dbgen.GetLocalAccountCredentialsRow{}, false
	}
	if err != nil {
		http.Error(w, "Could not check credentials", http.StatusInternalServerError)
		return dbgen.GetLocalAccountCredentialsRow{}, false
	}
	if subtle.ConstantTimeCompare(hashPassword(input.Password, account.PasswordSalt), account.PasswordHash) != 1 {
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return dbgen.GetLocalAccountCredentialsRow{}, false
	}
	if err := q.ClearAuthRateLimitWindow(ctx, dbgen.ClearAuthRateLimitWindowParams{
		Scope: passwordChecksByEmail.scope, SubjectKey: a.authRateKey(passwordChecksByEmail, input.Email), ExpiresAt: window,
	}); err != nil {
		http.Error(w, "Authentication is temporarily unavailable. Try again.", http.StatusServiceUnavailable)
		return dbgen.GetLocalAccountCredentialsRow{}, false
	}
	return account, true
}
