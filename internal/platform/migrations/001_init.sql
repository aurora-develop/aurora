-- ChatGPTClone initial schema. No import from legacy SQLite by design.
CREATE TABLE IF NOT EXISTS users (
 id text PRIMARY KEY,
 phone text NOT NULL UNIQUE,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS sessions (
 token_digest text PRIMARY KEY,
 user_id text REFERENCES users(id) ON DELETE CASCADE,
 pending_phone text,
 otp_digest text,
 csrf text,
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS sessions_expiry_idx ON sessions(expires_at);
CREATE TABLE IF NOT EXISTS provider_claims (
 provider_id text PRIMARY KEY,
 owner text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS provider_owner_idx ON provider_claims(owner);
CREATE TABLE IF NOT EXISTS ui_preferences (
 owner text PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 data jsonb NOT NULL DEFAULT '{}'::jsonb
);
CREATE TABLE IF NOT EXISTS chats (
 id text PRIMARY KEY,
 owner text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 account text NOT NULL,
 title text NOT NULL,
 pinned boolean NOT NULL DEFAULT false,
 archived boolean NOT NULL DEFAULT false,
 locked boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS chats_owner_idx ON chats(owner, updated_at DESC);
CREATE TABLE IF NOT EXISTS messages (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 chat_id text NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
 role text NOT NULL CHECK (role IN ('user','assistant','system')),
 content text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS messages_chat_idx ON messages(chat_id,id);
CREATE TABLE IF NOT EXISTS chat_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 owner text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 chat_id text NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
 payload jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS chat_events_idx ON chat_events(owner,chat_id,id);
CREATE TABLE IF NOT EXISTS media_objects (
 id text PRIMARY KEY,
 owner text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 mime text NOT NULL,
 size bigint NOT NULL,
 content bytea NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS session_archives (
 id text PRIMARY KEY,
 owner text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 label text NOT NULL,
 metadata jsonb NOT NULL,
 ciphertext bytea NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS api_keys (
 id text PRIMARY KEY,
 owner text NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 account text NOT NULL,
 title text NOT NULL,
 scope text NOT NULL CHECK (scope IN ('new','chat')),
 target text,
 prefix text NOT NULL,
 digest text NOT NULL UNIQUE,
 revoked boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS api_keys_owner_idx ON api_keys(owner, created_at DESC);
