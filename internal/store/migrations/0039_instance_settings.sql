-- instance_settings holds the instance-wide settings an admin changes in
-- Settings (ADR 0022): one row, a column per setting. With no row, each
-- setting has its column's default; later settings add columns.
-- sync_interval_seconds is how long after a server's last sync the schedule
-- syncs it again: 0 turns the schedule off, otherwise at least 15 minutes.
-- The default is 6 hours. Timestamps are UTC Unix milliseconds.

-- +goose Up
CREATE TABLE instance_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    sync_interval_seconds INTEGER NOT NULL DEFAULT 21600
        CHECK (sync_interval_seconds = 0 OR sync_interval_seconds >= 900),
    updated_at INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE instance_settings;
