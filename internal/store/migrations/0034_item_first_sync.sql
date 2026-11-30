-- library_items.first_sync_id is the sync (its job run ID) that first saved
-- the item; a later sync that sees it again leaves it. A retried attempt of
-- that sync still finds the items an earlier attempt saved, so the new-media
-- step gets them. Items saved before this have none ('').

-- +goose Up
ALTER TABLE library_items ADD COLUMN first_sync_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE library_items DROP COLUMN first_sync_id;
