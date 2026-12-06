-- Item details that users share (ADR 0037). An item_details row stands for
-- one exact set of an item's shared details: everything a sync reads for it
-- but the rating key, the poster path and the runtime, which stay on the
-- user's own library_items row. Its hash names those details, and each
-- item links to the row whose hash its own user's sync computed, so two
-- users who read the same film from Plex link to one row. A row is written
-- once and never updated; a row no item links to is deleted.
--
-- Nothing hangs off a details row yet. Vectors, facets and GUIDs move
-- under it in the migrations that follow.
--
-- hash is the 32 bytes of a SHA-256. SQL cannot compute it, so every item
-- saved before this gets a row of its own, named after the item. The next sync links the item to the
-- row of its real hash and the row made here goes.

-- +goose Up
CREATE TABLE item_details (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    hash BLOB NOT NULL UNIQUE CHECK (length(hash) > 0),
    created_at INTEGER NOT NULL
) STRICT;

INSERT INTO item_details (hash, created_at)
SELECT CAST('item:' || id AS BLOB), created_at FROM library_items;

ALTER TABLE library_items ADD COLUMN details_id INTEGER REFERENCES item_details (id);

UPDATE library_items
SET details_id = (SELECT d.id FROM item_details d WHERE d.hash = CAST('item:' || library_items.id AS BLOB));

CREATE INDEX idx_library_items_details ON library_items (details_id);

-- +goose Down
DROP INDEX idx_library_items_details;
ALTER TABLE library_items DROP COLUMN details_id;
DROP TABLE item_details;
