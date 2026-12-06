-- library_items keeps a hash of the details a sync last wrote for each item
-- (everything Plex sent for it: title, year, summary, poster, runtime,
-- facets and GUIDs). A resync compares it with what Plex sends now and only
-- marks an unchanged item seen, instead of deleting and rewriting its facet
-- and GUID rows. Items saved before this have no hash, so the next sync
-- rewrites them once and records one.

-- +goose Up
ALTER TABLE library_items ADD COLUMN details_hash TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE library_items DROP COLUMN details_hash;
