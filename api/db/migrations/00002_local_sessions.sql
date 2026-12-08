-- +goose Up
-- Only a hash of the browser's random token is stored in the database.
CREATE TABLE IF NOT EXISTS local_sessions (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    account_email text NOT NULL REFERENCES local_accounts(email) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS local_sessions_expires_at_idx ON local_sessions(expires_at);
