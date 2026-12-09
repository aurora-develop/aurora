CREATE TABLE IF NOT EXISTS session_accounts (
    id text PRIMARY KEY,
    owner text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_token text NOT NULL,
    access_token text,
    email text,
    valid boolean NOT NULL DEFAULT false,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS session_accounts_owner_idx ON session_accounts(owner);
CREATE UNIQUE INDEX IF NOT EXISTS session_accounts_owner_token_idx ON session_accounts(owner, session_token);
