-- +goose Up
CREATE TABLE IF NOT EXISTS local_accounts (
    email text PRIMARY KEY,
    password_salt bytea NOT NULL CHECK (octet_length(password_salt) = 16),
    password_hash bytea NOT NULL CHECK (octet_length(password_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT now()
);
