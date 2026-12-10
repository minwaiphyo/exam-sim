-- name: CreateLocalSession :exec
INSERT INTO local_sessions (token_hash, account_id, expires_at)
VALUES ($1, $2, $3);

-- name: DeleteLocalSession :exec
DELETE FROM local_sessions WHERE token_hash = $1;

-- name: DeleteAccountSessions :exec
DELETE FROM local_sessions WHERE account_id = $1;

-- name: DeleteExpiredLocalSessions :exec
DELETE FROM local_sessions WHERE expires_at <= now();

-- name: GetActiveLocalSessionAccount :one
SELECT account.id, account.email
FROM local_sessions AS session
JOIN local_accounts AS account ON account.id = session.account_id
WHERE session.token_hash = $1 AND session.expires_at > now() AND account.email_verified_at IS NOT NULL;
