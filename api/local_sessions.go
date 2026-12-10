package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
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

var errPasswordChanged = errors.New("password changed before session creation")

func (a localAuth) setSessionCookie(w http.ResponseWriter, value string, expires time.Time, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: value, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: a.secureCookies, Expires: expires, MaxAge: maxAge,
	})
}

func (a localAuth) createSession(w http.ResponseWriter, r *http.Request, accountID pgtype.UUID, passwordHash []byte) error {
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
	currentHash, err := queries.LockAccountPasswordHash(r.Context(), accountID)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(passwordHash, currentHash) != 1 {
		return errPasswordChanged
	}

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
		TokenHash: tokenHash[:],
		AccountID: accountID,
		ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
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

type sessionFailure struct {
	status  int
	code    string
	message string
}

// Protected handlers identify the account with the session cookie.
// The account always comes from the session, never from a client-supplied email.
func (a localAuth) signedInAccount(w http.ResponseWriter, r *http.Request) (dbgen.GetActiveLocalSessionAccountRow, *sessionFailure) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || len(cookie.Value) != 64 {
		a.setSessionCookie(w, "", time.Unix(1, 0), -1)
		return dbgen.GetActiveLocalSessionAccountRow{}, &sessionFailure{http.StatusUnauthorized, "unauthorized", "Sign in to continue"}
	}
	tokenHash := sha256.Sum256([]byte(cookie.Value))
	account, err := dbgen.New(a.db).GetActiveLocalSessionAccount(r.Context(), tokenHash[:])
	if errors.Is(err, pgx.ErrNoRows) {
		a.setSessionCookie(w, "", time.Unix(1, 0), -1)
		return dbgen.GetActiveLocalSessionAccountRow{}, &sessionFailure{http.StatusUnauthorized, "unauthorized", "Your session expired. Sign in again."}
	}
	if err != nil {
		// A database outage must not be mistaken for an expired session.
		return dbgen.GetActiveLocalSessionAccountRow{}, &sessionFailure{http.StatusServiceUnavailable, "session_unavailable", "Could not check your session. Please try again."}
	}
	return account, nil
}

func (a localAuth) me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	account, failure := a.signedInAccount(w, r)
	if failure != nil {
		http.Error(w, failure.message, failure.status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Email string `json:"email"`
	}{Email: account.Email})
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
