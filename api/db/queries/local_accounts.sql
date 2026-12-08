-- name: GetLocalAccountCredentials :one
SELECT password_salt, password_hash
FROM local_accounts
WHERE email = $1;
