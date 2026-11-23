-- Catalog: the libraries of each connected server as the user sees them,
-- their items with external IDs and facets, and the collections Plex already
-- has. Every row carries user_id, and children point at their parent through
-- the composite (id, user_id) key, so a row can never hang off another user's
-- parent.
--
-- A sync stamps every item and collection it sees with its job run ID in
-- last_sync_id. Items a finished sync did not see are soft-deleted
-- (deleted_at set); collections it did not see are removed.

-- +goose Up
CREATE TABLE libraries (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    connection_id TEXT NOT NULL,
    section_key TEXT NOT NULL CHECK (section_key <> ''),
    title TEXT NOT NULL DEFAULT '',
    media_type TEXT NOT NULL CHECK (media_type <> ''),
    synced_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    UNIQUE (connection_id, section_key),
    FOREIGN KEY (connection_id, user_id) REFERENCES plex_connections (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_libraries_user ON libraries (user_id);

CREATE TABLE library_items (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    library_id TEXT NOT NULL,
    rating_key TEXT NOT NULL CHECK (rating_key <> ''),
    media_type TEXT NOT NULL CHECK (media_type <> ''),
    plex_guid TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    year INTEGER NOT NULL DEFAULT 0,
    last_sync_id TEXT NOT NULL,
    deleted_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    UNIQUE (library_id, rating_key),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_library_items_user ON library_items (user_id);
CREATE INDEX idx_library_items_library_title ON library_items (library_id, title);

CREATE TABLE library_item_facets (
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('director', 'genre', 'actor')),
    value TEXT NOT NULL CHECK (value <> ''),
    position INTEGER NOT NULL,
    PRIMARY KEY (item_id, kind, value),
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_library_item_facets_value ON library_item_facets (user_id, kind, value);

CREATE TABLE library_item_guids (
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    guid TEXT NOT NULL CHECK (guid <> ''),
    PRIMARY KEY (item_id, guid),
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_library_item_guids_guid ON library_item_guids (user_id, guid);

CREATE TABLE plex_collections (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    library_id TEXT NOT NULL,
    rating_key TEXT NOT NULL CHECK (rating_key <> ''),
    title TEXT NOT NULL DEFAULT '',
    subtype TEXT NOT NULL DEFAULT '',
    last_sync_id TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    UNIQUE (library_id, rating_key),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_plex_collections_user ON plex_collections (user_id);

CREATE TABLE plex_collection_items (
    collection_id TEXT NOT NULL,
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    position INTEGER NOT NULL,
    PRIMARY KEY (collection_id, item_id),
    FOREIGN KEY (collection_id, user_id) REFERENCES plex_collections (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_plex_collection_items_item ON plex_collection_items (item_id);

-- +goose Down
DROP TABLE plex_collection_items;
DROP TABLE plex_collections;
DROP TABLE library_item_guids;
DROP TABLE library_item_facets;
DROP TABLE library_items;
DROP TABLE libraries;
