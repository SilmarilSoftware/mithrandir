-- Instance-wide auto-categorize settings: one row. after_sync is whether a
-- sync (or a library's first ready index after one) queues a categorization
-- of each enabled library on its own; off (0) until an admin turns it on.
-- With no row, it is off.

-- +goose Up
CREATE TABLE categorize_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    after_sync INTEGER NOT NULL CHECK (after_sync IN (0, 1)),
    updated_at INTEGER NOT NULL
) STRICT;

-- +goose Down
DROP TABLE categorize_settings;
