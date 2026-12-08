-- name: CreateLocalSession :exec
INSERT INTO local_sessions (token_hash, account_email, expires_at)
VALUES ($1, $2, $3);

-- name: DeleteLocalSession :exec
DELETE FROM local_sessions WHERE token_hash = $1;

-- name: DeleteExpiredLocalSessions :exec
DELETE FROM local_sessions WHERE expires_at <= now();

-- name: GetActiveLocalSessionEmail :one
SELECT account_email
FROM local_sessions
WHERE token_hash = $1 AND expires_at > now();
