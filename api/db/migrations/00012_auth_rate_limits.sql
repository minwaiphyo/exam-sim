-- +goose Up
CREATE TABLE auth_rate_limits (
    scope text NOT NULL,
    subject_key bytea NOT NULL,
    used integer NOT NULL CHECK (used > 0),
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (scope, subject_key)
);

CREATE INDEX auth_rate_limits_expiry_idx ON auth_rate_limits (expires_at);

-- +goose Down
DROP TABLE auth_rate_limits;
