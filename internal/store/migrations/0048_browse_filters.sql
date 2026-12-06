-- Browsing a large library read every item of the user to show one page.
--
-- idx_library_items_live holds a library's live items in title order with
-- what browse filters on (search title, year), so a page, a count or a
-- title search reads this index alone instead of the items' rows.
--
-- library_filters saves, per library, what the browse filters offer and how
-- many live items each matches: 'all' (value ''), each 'decade' (such as
-- '1990'), each 'genre', and 'collection' 'in' and 'none'. A finished sync
-- recounts them; counting genres reads every genre row of the library,
-- which took seconds on each browse call at 200,000 films.

-- +goose Up
CREATE INDEX idx_library_items_live ON library_items (user_id, library_id, title, id, search_title, year)
    WHERE deleted_at IS NULL;

CREATE TABLE library_filters (
    library_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('all', 'decade', 'genre', 'collection')),
    value TEXT NOT NULL,
    items INTEGER NOT NULL CHECK (items >= 0),
    PRIMARY KEY (library_id, user_id, kind, value),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;

-- Count the libraries that have finished a sync, as the next sync would.
INSERT INTO library_filters (library_id, user_id, kind, value, items)
SELECT l.id, l.user_id, 'all', '',
    (SELECT count(*) FROM library_items i WHERE i.user_id = l.user_id AND i.library_id = l.id AND i.deleted_at IS NULL)
FROM libraries l WHERE l.synced_at IS NOT NULL;

INSERT INTO library_filters (library_id, user_id, kind, value, items)
SELECT i.library_id, i.user_id, 'decade', CAST(i.year / 10 * 10 AS TEXT), count(*)
FROM library_items i JOIN libraries l ON l.id = i.library_id AND l.user_id = i.user_id
WHERE l.synced_at IS NOT NULL AND i.deleted_at IS NULL AND i.year > 0
GROUP BY i.library_id, i.user_id, i.year / 10;

INSERT INTO library_filters (library_id, user_id, kind, value, items)
SELECT i.library_id, i.user_id, 'genre', f.value, count(*)
FROM library_items i
JOIN libraries l ON l.id = i.library_id AND l.user_id = i.user_id
JOIN library_item_facets f ON f.item_id = i.id AND f.user_id = i.user_id AND f.kind = 'genre'
WHERE l.synced_at IS NOT NULL AND i.deleted_at IS NULL
GROUP BY i.library_id, i.user_id, f.value;

INSERT INTO library_filters (library_id, user_id, kind, value, items)
SELECT l.id, l.user_id, 'collection', c.value,
    (SELECT count(*) FROM library_items i WHERE i.user_id = l.user_id AND i.library_id = l.id AND i.deleted_at IS NULL
        AND (c.value = 'in') = EXISTS (SELECT 1 FROM plex_collection_items m WHERE m.item_id = i.id AND m.user_id = i.user_id))
FROM libraries l, (SELECT 'in' AS value UNION ALL SELECT 'none') c
WHERE l.synced_at IS NOT NULL;

-- +goose Down
DROP TABLE library_filters;
DROP INDEX idx_library_items_live;
