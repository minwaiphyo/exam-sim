-- +goose Up
ALTER TABLE local_accounts ADD COLUMN email_verified_at timestamptz;

CREATE TABLE email_verification_codes (
    account_id uuid PRIMARY KEY REFERENCES local_accounts(id) ON DELETE CASCADE,
    code_digest bytea NOT NULL CHECK (octet_length(code_digest) = 32),
    expires_at timestamptz NOT NULL,
    resend_after timestamptz NOT NULL,
    attempts_remaining smallint NOT NULL CHECK (attempts_remaining BETWEEN 0 AND 5)
);

-- +goose Down
DROP TABLE email_verification_codes;
ALTER TABLE local_accounts DROP COLUMN email_verified_at;
