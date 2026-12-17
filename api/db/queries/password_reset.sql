-- name: QueuePasswordReset :exec
INSERT INTO password_reset_requests (
    account_id, token_digest, delivery_nonce, expires_at, resend_after, next_delivery_at
)
SELECT id, $2, $3, clock_timestamp() + interval '30 minutes',
    clock_timestamp() + interval '1 minute', clock_timestamp()
FROM local_accounts WHERE email = $1
ON CONFLICT (account_id) DO UPDATE SET
    token_digest = EXCLUDED.token_digest,
    delivery_nonce = EXCLUDED.delivery_nonce,
    expires_at = EXCLUDED.expires_at,
    resend_after = EXCLUDED.resend_after,
    next_delivery_at = EXCLUDED.next_delivery_at,
    delivery_attempts = 0
WHERE password_reset_requests.resend_after <= clock_timestamp();

-- name: ClaimPasswordResetDelivery :one
WITH next_request AS (
    SELECT account_id
    FROM password_reset_requests
    WHERE next_delivery_at <= clock_timestamp() AND expires_at > clock_timestamp()
    ORDER BY next_delivery_at
    LIMIT 1 FOR UPDATE SKIP LOCKED
)
UPDATE password_reset_requests AS reset SET
    next_delivery_at = CASE WHEN reset.delivery_attempts < 2 THEN clock_timestamp() + interval '30 seconds' END,
    delivery_attempts = reset.delivery_attempts + 1
FROM next_request JOIN local_accounts AS account ON account.id = next_request.account_id
WHERE reset.account_id = next_request.account_id
RETURNING reset.account_id, reset.delivery_nonce, account.email;

-- name: FinishPasswordResetDelivery :exec
UPDATE password_reset_requests SET delivery_nonce = NULL, next_delivery_at = NULL
WHERE account_id = $1 AND delivery_nonce = $2;

-- name: FindUsablePasswordReset :one
SELECT reset.account_id, account.email FROM password_reset_requests AS reset
JOIN local_accounts AS account ON account.id = reset.account_id
WHERE reset.token_digest = $1 AND reset.expires_at > clock_timestamp();

-- name: ConsumePasswordReset :execrows
DELETE FROM password_reset_requests
WHERE account_id = $1 AND token_digest = $2 AND expires_at > clock_timestamp();

-- name: UpdateResetPassword :exec
UPDATE local_accounts
SET password_hash = $2, password_salt = $3, email_verified_at = COALESCE(email_verified_at, clock_timestamp())
WHERE id = $1;
