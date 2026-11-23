-- Instance-wide settings: one row. Timestamps are UTC Unix milliseconds.

-- +goose Up
CREATE TABLE app_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    plex_client_identifier TEXT NOT NULL CHECK (plex_client_identifier <> ''),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE app_settings;
