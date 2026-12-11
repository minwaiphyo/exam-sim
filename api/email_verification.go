package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

var errVerificationResendThrottled = errors.New("verification resend limit reached")

type verificationEmail struct {
	key  []byte
	send func(context.Context, string, string, string) error
}

func (v verificationEmail) codeDigest(accountID pgtype.UUID, code string) []byte {
	mac := hmac.New(sha256.New, v.key)
	mac.Write(accountID.Bytes[:])
	mac.Write([]byte(code))
	return mac.Sum(nil)
}

func (a localAuth) issueVerificationCode(ctx context.Context, q *dbgen.Queries, accountID pgtype.UUID) (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%06d", value.Int64())
	_, err = q.IssueEmailVerificationCode(ctx, dbgen.IssueEmailVerificationCodeParams{
		AccountID: accountID, CodeDigest: a.verification.codeDigest(accountID, code),
	})
	return code, err
}

func (a localAuth) sendVerificationCode(w http.ResponseWriter, r *http.Request, email, code string, success int) {
	body := "Your verification code is " + code +
		".\r\n\r\nIt expires in 10 minutes. If you did not sign up, you can ignore this email.\r\n"
	if err := a.verification.send(r.Context(), email, "Verify your ExamSim email", body); err != nil {
		http.Error(w, "Could not send the verification email. Try resending in a minute.", http.StatusBadGateway)
		return
	}
	w.WriteHeader(success)
}

func (a localAuth) resendVerification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	input, ok := readCredentials(w, r)
	if !ok {
		return
	}
	account, ok := a.checkCredentials(w, r, input)
	if !ok {
		return
	}
	ctx := r.Context()
	var code string
	var alreadyVerified bool
	var retry int
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		_, err := q.LockUnverifiedAccount(ctx, account.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			alreadyVerified = true
			return nil
		}
		if err != nil {
			return err
		}
		code, err = a.issueVerificationCode(ctx, q, account.ID)
		if err != nil {
			return err
		}
		_, retry, err = a.takeAuthRateLimit(ctx, q, verificationResendsByEmail, input.Email)
		if retry > 0 {
			return errVerificationResendThrottled
		}
		return err
	})
	switch {
	case errors.Is(err, errVerificationResendThrottled):
		writeAuthRateLimit(w, retry)
	case errors.Is(err, pgx.ErrNoRows):
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Wait a minute before requesting another code.", http.StatusTooManyRequests)
	case err != nil:
		http.Error(w, "Could not request a verification code.", http.StatusServiceUnavailable)
	case alreadyVerified:
		http.Error(w, "This email is already verified. Sign in to continue.", http.StatusConflict)
	default:
		a.sendVerificationCode(w, r, input.Email, code, http.StatusNoContent)
	}
}

func (a localAuth) verifyEmail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		credentials
		Code string `json:"code"`
	}
	if !readAuthJSON(w, r, &input) || !validateCredentials(w, &input.credentials) {
		return
	}
	if len(input.Code) != 6 {
		http.Error(w, "Enter the six-digit code.", http.StatusBadRequest)
		return
	}
	for _, digit := range input.Code {
		if digit < '0' || digit > '9' {
			http.Error(w, "Enter the six-digit code.", http.StatusBadRequest)
			return
		}
	}
	account, ok := a.checkCredentials(w, r, input.credentials)
	if !ok {
		return
	}
	ctx := r.Context()
	var verified bool
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if _, err := q.LockUnverifiedAccount(ctx, account.ID); err != nil {
			return err
		}
		digest, err := q.GetActiveEmailVerificationCode(ctx, account.ID)
		if err != nil {
			return err
		}
		if !hmac.Equal(digest, a.verification.codeDigest(account.ID, input.Code)) {
			return q.RecordInvalidVerificationAttempt(ctx, account.ID)
		}
		if err := q.MarkLocalEmailVerified(ctx, account.ID); err != nil {
			return err
		}
		if err := q.DeleteEmailVerificationCode(ctx, account.ID); err != nil {
			return err
		}
		verified = true
		return nil
	})
	switch {
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "Could not verify this email. Try again.", http.StatusServiceUnavailable)
	case !verified:
		http.Error(w, "This code is invalid or expired. Check it or request a new code.", http.StatusBadRequest)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
