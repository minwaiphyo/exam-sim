-- name: CreateLocalAccount :one
INSERT INTO local_accounts (email, password_salt, password_hash)
VALUES ($1, $2, $3)
ON CONFLICT (email) DO NOTHING
RETURNING id;

-- name: GetLocalAccountCredentials :one
SELECT id, password_salt, password_hash, email_verified_at
FROM local_accounts
WHERE email = $1;

-- name: LockUnverifiedAccount :one
SELECT id FROM local_accounts
WHERE id = $1 AND email_verified_at IS NULL
FOR UPDATE;

-- name: MarkLocalEmailVerified :exec
UPDATE local_accounts SET email_verified_at = now() WHERE id = $1;

-- name: LockAccountPasswordHash :one
SELECT password_hash FROM local_accounts WHERE id = $1 FOR UPDATE;
