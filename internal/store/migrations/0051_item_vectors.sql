-- Vectors move under the shared details row (ADR 0037): one vector for each
-- details row and embed model fingerprint, whoever's index run made it, so
-- a second user with the same films embeds nothing. content_hash is the
-- hash of the search document the vector was made from.
--
-- library_items.indexed_details_id names the details row whose vectors
-- search reads for the item. Publishing an index moves it to the item's
-- current details row once that has a vector, so an item whose details
-- changed stays searchable by its old vector until it is embedded again,
-- and an index run copies the old vector instead of embedding when the
-- document did not change.
--
-- Each stored embedding moves to its item's details row. Where several
-- items link to one row, the newest embedding is kept.

-- +goose Up
CREATE TABLE item_vectors (
    details_id INTEGER NOT NULL REFERENCES item_details (id) ON DELETE CASCADE,
    fingerprint TEXT NOT NULL CHECK (fingerprint <> ''),
    content_hash TEXT NOT NULL CHECK (content_hash <> ''),
    vector BLOB NOT NULL CHECK (length(vector) > 0 AND length(vector) % 4 = 0),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (details_id, fingerprint)
) STRICT;

INSERT INTO item_vectors (details_id, fingerprint, content_hash, vector, created_at)
SELECT i.details_id, e.fingerprint, e.content_hash, e.vector, e.updated_at
FROM library_item_embeddings e
JOIN library_items i ON i.id = e.item_id AND i.user_id = e.user_id
WHERE true
ORDER BY e.updated_at DESC, e.item_id
ON CONFLICT (details_id, fingerprint) DO NOTHING;

ALTER TABLE library_items ADD COLUMN indexed_details_id INTEGER REFERENCES item_details (id);

UPDATE library_items SET indexed_details_id = details_id
WHERE EXISTS (SELECT 1 FROM library_item_embeddings e
              WHERE e.item_id = library_items.id AND e.user_id = library_items.user_id);

CREATE INDEX idx_library_items_indexed_details ON library_items (indexed_details_id);

DROP TABLE library_item_embeddings;

-- +goose Down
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
CREATE INDEX idx_library_item_embeddings_item ON library_item_embeddings (item_id, user_id);

-- Every item gets its own copy again: the vector of its current details
-- first, then the one search still read for it.
INSERT INTO library_item_embeddings (item_id, user_id, fingerprint, content_hash, vector, created_at, updated_at)
SELECT i.id, i.user_id, v.fingerprint, v.content_hash, v.vector, v.created_at, v.created_at
FROM library_items i
JOIN item_vectors v ON v.details_id = i.details_id;

INSERT INTO library_item_embeddings (item_id, user_id, fingerprint, content_hash, vector, created_at, updated_at)
SELECT i.id, i.user_id, v.fingerprint, v.content_hash, v.vector, v.created_at, v.created_at
FROM library_items i
JOIN item_vectors v ON v.details_id = i.indexed_details_id
WHERE true
ON CONFLICT (item_id, fingerprint) DO NOTHING;

DROP INDEX idx_library_items_indexed_details;
ALTER TABLE library_items DROP COLUMN indexed_details_id;
DROP TABLE item_vectors;
