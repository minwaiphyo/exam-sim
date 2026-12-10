-- +goose Up
CREATE TABLE password_reset_requests (
    account_id uuid PRIMARY KEY REFERENCES local_accounts(id) ON DELETE CASCADE,
    token_digest bytea NOT NULL UNIQUE CHECK (octet_length(token_digest) = 32),
    delivery_nonce bytea CHECK (octet_length(delivery_nonce) = 32),
    expires_at timestamptz NOT NULL,
    resend_after timestamptz NOT NULL,
    next_delivery_at timestamptz,
    delivery_attempts integer NOT NULL DEFAULT 0 CHECK (delivery_attempts BETWEEN 0 AND 3)
);

CREATE INDEX password_reset_due_delivery_idx
    ON password_reset_requests (next_delivery_at) WHERE next_delivery_at IS NOT NULL;

-- +goose Down
DROP TABLE password_reset_requests;
