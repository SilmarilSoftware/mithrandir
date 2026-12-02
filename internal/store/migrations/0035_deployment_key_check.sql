-- deployment_key_check holds one value sealed under the deployment key, so
-- startup can tell a wrong key from the right one before anything else is
-- opened (ADR 0022). The value carries no secret: only the key matters.
-- Timestamps are UTC Unix milliseconds.

-- +goose Up
CREATE TABLE deployment_key_check (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    check_sealed BLOB NOT NULL CHECK (length(check_sealed) > 0),
    created_at INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE deployment_key_check;
