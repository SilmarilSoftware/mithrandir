-- Facets and GUIDs move under the shared details row (ADR 0037): the cast,
-- crew, genres, studio, labels and external IDs of one set of details are
-- stored once, whoever's sync read them first, and every item linked to
-- the details reads them through its own row. The rows of a details row
-- are written with it and never change.
--
-- Both tables are keyed by the details row, so each is stored as its
-- primary key alone, and neither keeps an index by value: nothing looks an
-- item up by a facet value or a GUID without starting from the user's
-- items.
--
-- Each stored row moves to its item's details row. Items that link to one
-- row were written from the same details, so their rows are the same.
--
-- A details row no item links to (search still reads its vector for an
-- item that has moved on) has no item to take facets from. It gives up its
-- hash, so a sync that reads the same details again adds a new row with
-- its facets instead of linking to one that has none.

-- +goose Up
CREATE TABLE item_facets (
    details_id INTEGER NOT NULL REFERENCES item_details (id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('director', 'genre', 'actor', 'studio', 'label')),
    value TEXT NOT NULL CHECK (value <> ''),
    position INTEGER NOT NULL,
    PRIMARY KEY (details_id, kind, value)
) STRICT, WITHOUT ROWID;

CREATE TABLE item_guids (
    details_id INTEGER NOT NULL REFERENCES item_details (id) ON DELETE CASCADE,
    guid TEXT NOT NULL CHECK (guid <> ''),
    PRIMARY KEY (details_id, guid)
) STRICT, WITHOUT ROWID;

INSERT INTO item_facets (details_id, kind, value, position)
SELECT i.details_id, f.kind, f.value, f.position
FROM library_item_facets f
JOIN library_items i ON i.id = f.item_id AND i.user_id = f.user_id
WHERE true
ON CONFLICT (details_id, kind, value) DO NOTHING;

INSERT INTO item_guids (details_id, guid)
SELECT i.details_id, g.guid
FROM library_item_guids g
JOIN library_items i ON i.id = g.item_id AND i.user_id = g.user_id
WHERE true
ON CONFLICT (details_id, guid) DO NOTHING;

UPDATE item_details SET hash = CAST('unlinked:' || id AS BLOB)
WHERE NOT EXISTS (SELECT 1 FROM library_items i WHERE i.details_id = item_details.id);

DROP TABLE library_item_facets;
DROP TABLE library_item_guids;

-- +goose Down
CREATE TABLE library_item_facets (
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('director', 'genre', 'actor', 'studio', 'label')),
    value TEXT NOT NULL CHECK (value <> ''),
    position INTEGER NOT NULL,
    PRIMARY KEY (item_id, kind, value),
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_library_item_facets_value ON library_item_facets (user_id, kind, value);
CREATE INDEX idx_library_item_facets_item ON library_item_facets (item_id, user_id);

CREATE TABLE library_item_guids (
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    guid TEXT NOT NULL CHECK (guid <> ''),
    PRIMARY KEY (item_id, guid),
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_library_item_guids_guid ON library_item_guids (user_id, guid);
CREATE INDEX idx_library_item_guids_item ON library_item_guids (item_id, user_id);

-- Every item gets its own copy again.
INSERT INTO library_item_facets (item_id, user_id, kind, value, position)
SELECT i.id, i.user_id, f.kind, f.value, f.position
FROM library_items i
JOIN item_facets f ON f.details_id = i.details_id;

INSERT INTO library_item_guids (item_id, user_id, guid)
SELECT i.id, i.user_id, g.guid
FROM library_items i
JOIN item_guids g ON g.details_id = i.details_id;

DROP TABLE item_guids;
DROP TABLE item_facets;
