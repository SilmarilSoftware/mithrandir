-- A managed output the user deleted from Plex is kept, marked with when it
-- went, instead of being removed: its proposal stays applied and still
-- points at it. Every read of managed outputs leaves deleted ones out.

-- +goose Up
ALTER TABLE managed_outputs ADD COLUMN deleted_at INTEGER;

-- +goose Down
ALTER TABLE managed_outputs DROP COLUMN deleted_at;
