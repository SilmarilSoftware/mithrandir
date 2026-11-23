-- Identity: users, their Plex credentials, sessions, invitations and sign-in
-- flows. Keys are text UUIDs; timestamps are UTC Unix milliseconds. Secret
-- columns (*_sealed) hold bytes the caller has already sealed; the store never
-- sees plaintext. Hashes are SHA-256 (32 bytes).
--
-- Tenant-owned rows carry user_id and a UNIQUE (id, user_id) pair so child
-- rows can use composite foreign keys. Tenant queries reach them only through
-- the tenant_users view, the one place that says which users are live.

-- +goose Up
CREATE TABLE users (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    plex_uuid TEXT NOT NULL UNIQUE CHECK (plex_uuid <> ''),
    username TEXT NOT NULL DEFAULT '',
    display_name TEXT NOT NULL DEFAULT '',
    email TEXT,
    avatar_url TEXT,
    role TEXT NOT NULL CHECK (role IN ('admin', 'member')),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    last_login_at INTEGER,
    disabled_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    CHECK ((status = 'disabled') = (disabled_at IS NOT NULL))
) STRICT;

-- The tenancy predicate: only active users own anything a query can see.
CREATE VIEW tenant_users AS
SELECT id, role FROM users WHERE status = 'active';

CREATE TABLE plex_credentials (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
    account_token_sealed BLOB NOT NULL CHECK (length(account_token_sealed) > 0),
    token_kind TEXT NOT NULL DEFAULT 'plex_account' CHECK (token_kind IN ('plex_account')),
    verified_at INTEGER NOT NULL CHECK (verified_at > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id)
) STRICT;

CREATE TABLE auth_sessions (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    csrf_sealed BLOB NOT NULL CHECK (length(csrf_sealed) > 0),
    last_seen_at INTEGER NOT NULL CHECK (last_seen_at > 0),
    idle_expires_at INTEGER NOT NULL CHECK (idle_expires_at > 0),
    absolute_expires_at INTEGER NOT NULL CHECK (absolute_expires_at > 0),
    revoked_at INTEGER,
    created_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    CHECK (idle_expires_at <= absolute_expires_at)
) STRICT;
CREATE INDEX idx_auth_sessions_user ON auth_sessions (user_id, revoked_at, idle_expires_at);
CREATE INDEX idx_auth_sessions_absolute_expiry ON auth_sessions (absolute_expires_at);

CREATE TABLE invitations (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    capability_hash BLOB NOT NULL UNIQUE CHECK (length(capability_hash) = 32),
    kind TEXT NOT NULL CHECK (kind IN ('setup', 'member')),
    granted_role TEXT NOT NULL CHECK (granted_role IN ('admin', 'member')),
    created_by_user_id TEXT REFERENCES users (id) ON DELETE CASCADE,
    claimed_by_user_id TEXT REFERENCES users (id) ON DELETE SET NULL,
    expires_at INTEGER NOT NULL CHECK (expires_at > 0),
    consumed_at INTEGER,
    revoked_at INTEGER,
    created_at INTEGER NOT NULL,
    UNIQUE (id, created_by_user_id),
    CHECK (
        (kind = 'setup' AND granted_role = 'admin' AND created_by_user_id IS NULL)
        OR
        (kind = 'member' AND granted_role = 'member' AND created_by_user_id IS NOT NULL)
    )
) STRICT;
CREATE INDEX idx_invitations_expiry ON invitations (kind, expires_at, consumed_at, revoked_at);

-- A sign-in in progress, before any user is known.
CREATE TABLE auth_flows (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    state_hash BLOB NOT NULL UNIQUE CHECK (length(state_hash) = 32),
    kind TEXT NOT NULL CHECK (kind IN ('login', 'setup', 'member')),
    invitation_id TEXT REFERENCES invitations (id) ON DELETE CASCADE,
    plex_pin_id INTEGER NOT NULL CHECK (plex_pin_id > 0),
    plex_pin_code_sealed BLOB NOT NULL CHECK (length(plex_pin_code_sealed) > 0),
    return_path TEXT NOT NULL DEFAULT '/',
    expires_at INTEGER NOT NULL CHECK (expires_at > 0),
    consumed_at INTEGER,
    created_at INTEGER NOT NULL,
    CHECK (
        (kind = 'login' AND invitation_id IS NULL)
        OR
        (kind IN ('setup', 'member') AND invitation_id IS NOT NULL)
    )
) STRICT;
CREATE INDEX idx_auth_flows_expiry ON auth_flows (expires_at, consumed_at);

-- +goose Down
DROP TABLE auth_flows;
DROP TABLE invitations;
DROP TABLE auth_sessions;
DROP TABLE plex_credentials;
DROP VIEW tenant_users;
DROP TABLE users;
