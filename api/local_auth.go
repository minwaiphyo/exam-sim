package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"
)

type localAuth struct {
	db            *pgxpool.Pool
	secureCookies bool
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var input credentials
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return input, false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "Expected one JSON object", http.StatusBadRequest)
		return input, false
	}

	input.Email = strings.ToLower(strings.TrimSpace(input.Email))
	address, err := mail.ParseAddress(input.Email)
	if err != nil || address.Address != input.Email ||
		len(input.Email) > 254 || len(input.Password) == 0 || len(input.Password) > 1024 {
		http.Error(w, "Invalid email or password", http.StatusBadRequest)
		return input, false
	}

	return input, true
}

func hashPassword(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}

func (a localAuth) signup(w http.ResponseWriter, r *http.Request) {
	input, ok := readCredentials(w, r)
	if !ok {
		return
	}
	if utf8.RuneCountInString(input.Password) < 12 {
		http.Error(w, "Use at least 12 characters", http.StatusBadRequest)
		return
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		http.Error(w, "Could not create account", http.StatusInternalServerError)
		return
	}

	result, err := a.db.Exec(r.Context(), `
		INSERT INTO local_accounts (email, password_salt, password_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT (email) DO NOTHING
	`, input.Email, salt, hashPassword(input.Password, salt))

	if err != nil {
		http.Error(w, "Could not create account", http.StatusInternalServerError)
		return
	}
	if result.RowsAffected() == 0 {
		http.Error(w, "Account already exists", http.StatusConflict)
		return
	}

	w.WriteHeader(http.StatusCreated)
}

func (a localAuth) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	input, ok := readCredentials(w, r)
	if !ok {
		return
	}

	var salt, storedHash []byte
	err := a.db.QueryRow(r.Context(), `
		SELECT password_salt, password_hash
		FROM local_accounts WHERE email = $1
	`, input.Email).Scan(&salt, &storedHash)

	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "Could not check credentials", http.StatusInternalServerError)
		return
	}
	if subtle.ConstantTimeCompare(hashPassword(input.Password, salt), storedHash) != 1 {
		http.Error(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}

	if err := a.createSession(w, r, input.Email); err != nil {
		http.Error(w, "Could not start your session. Please try again.", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
