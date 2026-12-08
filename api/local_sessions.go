package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

const sessionCookieName = "examsim_session"
const sessionLifetime = 8 * time.Hour

func (a localAuth) setSessionCookie(w http.ResponseWriter, value string, expires time.Time, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: value, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: a.secureCookies, Expires: expires, MaxAge: maxAge,
	})
}

func (a localAuth) createSession(w http.ResponseWriter, r *http.Request, email string) error {
	var randomBytes [32]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		return err
	}
	token := hex.EncodeToString(randomBytes[:])
	tokenHash := sha256.Sum256([]byte(token))
	expires := time.Now().Add(sessionLifetime)

	transaction, err := a.db.Begin(r.Context())
	if err != nil {
		return err
	}
	defer transaction.Rollback(r.Context())
	queries := dbgen.New(transaction)

	// Rotate this browser's old session on login. Other devices stay signed in.
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		oldHash := sha256.Sum256([]byte(cookie.Value))
		if err := queries.DeleteLocalSession(r.Context(), oldHash[:]); err != nil {
			return err
		}
	}
	if err := queries.DeleteExpiredLocalSessions(r.Context()); err != nil {
		return err
	}
	if err := queries.CreateLocalSession(r.Context(), dbgen.CreateLocalSessionParams{
		TokenHash:    tokenHash[:],
		AccountEmail: email,
		ExpiresAt:    pgtype.Timestamptz{Time: expires, Valid: true},
	}); err != nil {
		return err
	}
	if err := transaction.Commit(r.Context()); err != nil {
		return err
	}

	// Send the cookie only after the database has committed the session.
	a.setSessionCookie(w, token, expires, int(sessionLifetime.Seconds()))
	return nil
}

// Call this at the start of each protected handler, including future exam APIs.
// The account always comes from the session, never from a client-supplied email.
func (a localAuth) signedInEmail(w http.ResponseWriter, r *http.Request) (string, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || len(cookie.Value) != 64 {
		a.setSessionCookie(w, "", time.Unix(1, 0), -1)
		http.Error(w, "Sign in to continue", http.StatusUnauthorized)
		return "", false
	}
	tokenHash := sha256.Sum256([]byte(cookie.Value))
	email, err := dbgen.New(a.db).GetActiveLocalSessionEmail(r.Context(), tokenHash[:])
	if errors.Is(err, pgx.ErrNoRows) {
		a.setSessionCookie(w, "", time.Unix(1, 0), -1)
		http.Error(w, "Your session expired. Sign in again.", http.StatusUnauthorized)
		return "", false
	}
	if err != nil {
		// A database outage must not be mistaken for an expired session.
		http.Error(w, "Could not check your session. Please try again.", http.StatusServiceUnavailable)
		return "", false
	}
	return email, true
}

func (a localAuth) me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	email, ok := a.signedInEmail(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Email string `json:"email"`
	}{Email: email})
}

func (a localAuth) logout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		tokenHash := sha256.Sum256([]byte(cookie.Value))
		if err := dbgen.New(a.db).DeleteLocalSession(r.Context(), tokenHash[:]); err != nil {
			http.Error(w, "Could not sign out. Please try again.", http.StatusServiceUnavailable)
			return
		}
	}
	a.setSessionCookie(w, "", time.Unix(1, 0), -1)
	w.WriteHeader(http.StatusNoContent)
}
