-- library_items.duration_ms is the item's runtime as Plex reports it, in
-- milliseconds, or 0 when Plex has none. Existing rows start at 0 and the
-- next sync of their library fills them in. Chat's filter_library filters on
-- it in whole minutes.

-- +goose Up
ALTER TABLE library_items ADD COLUMN duration_ms INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE library_items DROP COLUMN duration_ms;
