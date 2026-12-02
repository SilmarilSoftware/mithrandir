-- The instance's Plex webhook: one row. Plex posts library events to
-- /api/v1/webhooks/plex/{secret}; secret_sealed holds that secret, sealed
-- against this table, column and row "1". user_id is the admin who last made
-- it, whose connections and libraries a webhook syncs. last_event_at is when
-- an event with the secret last arrived, or NULL.

-- +goose Up
CREATE TABLE plex_webhook (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    user_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    secret_sealed BLOB NOT NULL CHECK (length(secret_sealed) > 0),
    last_event_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE plex_webhook;
