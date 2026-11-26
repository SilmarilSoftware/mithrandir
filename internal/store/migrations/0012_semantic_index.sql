-- Semantic index: one embedding per item and embedding model, and the
-- index state of each library.
--
-- An embedding is keyed by item and model fingerprint (provider type, model
-- name and dimensions), so a library re-embedding for a new model keeps its
-- ready index searchable until the new one is published. content_hash covers
-- the item's search document; a changed hash means the item is embedded
-- again. vector holds the floats as little-endian float32, the format
-- sqlite-vec reads.
--
-- A library has at most one index building and one ready. Publishing makes
-- the building index ready and drops the old one, with the embeddings of any
-- other fingerprint, in one transaction.

-- +goose Up
CREATE TABLE library_item_embeddings (
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    fingerprint TEXT NOT NULL CHECK (fingerprint <> ''),
    content_hash TEXT NOT NULL CHECK (content_hash <> ''),
    vector BLOB NOT NULL CHECK (length(vector) > 0 AND length(vector) % 4 = 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (item_id, fingerprint),
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_library_item_embeddings_user ON library_item_embeddings (user_id);

CREATE TABLE library_embedding_indexes (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    library_id TEXT NOT NULL,
    fingerprint TEXT NOT NULL CHECK (fingerprint <> ''),
    state TEXT NOT NULL CHECK (state IN ('building', 'ready')),
    items_total INTEGER NOT NULL DEFAULT 0 CHECK (items_total >= 0),
    items_embedded INTEGER NOT NULL DEFAULT 0 CHECK (items_embedded >= 0),
    ready_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE UNIQUE INDEX idx_library_embedding_indexes_one_per_state ON library_embedding_indexes (library_id, state);
CREATE INDEX idx_library_embedding_indexes_user ON library_embedding_indexes (user_id);

-- +goose Down
DROP TABLE library_embedding_indexes;
DROP TABLE library_item_embeddings;
