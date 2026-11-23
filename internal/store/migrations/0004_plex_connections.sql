-- Plex connections: a user's verified link to one Plex Media Server, with
-- the endpoint that passed the identity check, the user's role on that
-- server, and the sealed server token. One row per user and server.

-- +goose Up
CREATE TABLE plex_connections (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    machine_identifier TEXT NOT NULL CHECK (machine_identifier <> ''),
    name TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL CHECK (role IN ('owner', 'shared')),
    base_url TEXT NOT NULL CHECK (base_url <> ''),
    endpoint_kind TEXT NOT NULL CHECK (endpoint_kind IN ('local', 'remote', 'relay')),
    server_token_sealed BLOB NOT NULL CHECK (length(server_token_sealed) > 0),
    verified_at INTEGER NOT NULL CHECK (verified_at > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    UNIQUE (user_id, machine_identifier)
) STRICT;

-- +goose Down
DROP TABLE plex_connections;
