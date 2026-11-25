-- Catalog details: each item's studio and Plex labels become facets, and the
-- item keeps its summary. The candidate engine groups by studio and label,
-- and categorization cards on larger context windows carry the summary.
-- SQLite cannot change a CHECK constraint in place, so the facets table is
-- rebuilt with the wider set of kinds.

-- +goose Up
ALTER TABLE library_items ADD COLUMN summary TEXT NOT NULL DEFAULT '';

CREATE TABLE library_item_facets_new (
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('director', 'genre', 'actor', 'studio', 'label')),
    value TEXT NOT NULL CHECK (value <> ''),
    position INTEGER NOT NULL,
    PRIMARY KEY (item_id, kind, value),
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
INSERT INTO library_item_facets_new (item_id, user_id, kind, value, position)
SELECT item_id, user_id, kind, value, position FROM library_item_facets;
DROP TABLE library_item_facets;
ALTER TABLE library_item_facets_new RENAME TO library_item_facets;
CREATE INDEX idx_library_item_facets_value ON library_item_facets (user_id, kind, value);

-- +goose Down
CREATE TABLE library_item_facets_old (
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('director', 'genre', 'actor')),
    value TEXT NOT NULL CHECK (value <> ''),
    position INTEGER NOT NULL,
    PRIMARY KEY (item_id, kind, value),
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
INSERT INTO library_item_facets_old (item_id, user_id, kind, value, position)
SELECT item_id, user_id, kind, value, position FROM library_item_facets
WHERE kind IN ('director', 'genre', 'actor');
DROP TABLE library_item_facets;
ALTER TABLE library_item_facets_old RENAME TO library_item_facets;
CREATE INDEX idx_library_item_facets_value ON library_item_facets (user_id, kind, value);

ALTER TABLE library_items DROP COLUMN summary;
