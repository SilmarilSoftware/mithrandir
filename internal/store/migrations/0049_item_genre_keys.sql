-- library_items keeps its genres in one column, genre_keys: each genre in
-- ASCII lower case between unit separators (char 31), such as
-- "\x1fcomedy\x1fdrama\x1f", or '' with none. idx_library_items_live holds
-- it, so browse filters a genre while it walks or counts that index, instead
-- of looking up each item's genre rows (about 1 s per count at 200,000
-- films). A sync writes it with the item's facets.

-- +goose Up
ALTER TABLE library_items ADD COLUMN genre_keys TEXT NOT NULL DEFAULT '';

UPDATE library_items SET genre_keys = coalesce((
    SELECT char(31) || group_concat(lower(f.value), char(31)) || char(31)
    FROM library_item_facets f
    WHERE f.item_id = library_items.id AND f.user_id = library_items.user_id AND f.kind = 'genre'
), '');

DROP INDEX idx_library_items_live;
CREATE INDEX idx_library_items_live ON library_items (user_id, library_id, title, id, search_title, year, genre_keys)
    WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX idx_library_items_live;
CREATE INDEX idx_library_items_live ON library_items (user_id, library_id, title, id, search_title, year)
    WHERE deleted_at IS NULL;
ALTER TABLE library_items DROP COLUMN genre_keys;
