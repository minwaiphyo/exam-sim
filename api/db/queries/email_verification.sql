-- name: IssueEmailVerificationCode :one
INSERT INTO email_verification_codes (account_id, code_digest, expires_at, resend_after, attempts_remaining)
VALUES ($1, $2, clock_timestamp() + interval '10 minutes', clock_timestamp() + interval '1 minute', 5)
ON CONFLICT (account_id) DO UPDATE
SET code_digest = EXCLUDED.code_digest,
    expires_at = EXCLUDED.expires_at,
    resend_after = EXCLUDED.resend_after,
    attempts_remaining = EXCLUDED.attempts_remaining
WHERE email_verification_codes.resend_after <= clock_timestamp()
RETURNING account_id;

-- name: GetActiveEmailVerificationCode :one
SELECT code_digest FROM email_verification_codes
WHERE account_id = $1 AND expires_at > clock_timestamp() AND attempts_remaining > 0;

-- name: RecordInvalidVerificationAttempt :exec
UPDATE email_verification_codes
SET attempts_remaining = attempts_remaining - 1
WHERE account_id = $1 AND attempts_remaining > 0;

-- name: DeleteEmailVerificationCode :exec
DELETE FROM email_verification_codes WHERE account_id = $1;
