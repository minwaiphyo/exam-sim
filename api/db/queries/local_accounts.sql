-- name: CreateLocalAccount :execrows
INSERT INTO local_accounts (email, password_salt, password_hash)
VALUES ($1, $2, $3)
ON CONFLICT (email) DO NOTHING;

-- name: GetLocalAccountCredentials :one
SELECT id, password_salt, password_hash
FROM local_accounts
WHERE email = $1;
