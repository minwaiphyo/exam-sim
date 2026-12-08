-- +goose Up
ALTER TABLE local_accounts
    ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid();

ALTER TABLE local_sessions ADD COLUMN account_id uuid;

UPDATE local_sessions AS session
SET account_id = account.id
FROM local_accounts AS account
WHERE account.email = session.account_email;

ALTER TABLE local_sessions DROP COLUMN account_email;
ALTER TABLE local_accounts DROP CONSTRAINT local_accounts_pkey;
ALTER TABLE local_accounts
    ADD CONSTRAINT local_accounts_pkey PRIMARY KEY (id),
    ADD CONSTRAINT local_accounts_email_key UNIQUE (email);

ALTER TABLE local_sessions
    ALTER COLUMN account_id SET NOT NULL,
    ADD CONSTRAINT local_sessions_account_id_fkey
        FOREIGN KEY (account_id) REFERENCES local_accounts(id) ON DELETE CASCADE;

CREATE INDEX local_sessions_account_id_idx ON local_sessions(account_id);
