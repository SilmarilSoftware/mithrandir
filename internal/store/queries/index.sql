-- Semantic index queries. Every query is scoped to @user_id; reads join
-- tenant_users. Vectors are shared rows (ADR 0037): a query reaches them
-- only through the user's own library_items.

-- name: ListItemsWithoutVector :many
-- The library's live items whose details have no vector for the model.
SELECT i.id
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.library_id = @library_id AND i.user_id = @user_id AND i.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM item_vectors v WHERE v.details_id = i.details_id AND v.fingerprint = @fingerprint)
ORDER BY i.id;

-- name: CountLiveItems :one
SELECT count(*)
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.library_id = @library_id AND i.user_id = @user_id AND i.deleted_at IS NULL;

-- name: ListItemDetailsLinks :many
-- The details row each of these items of the library links to.
SELECT i.id, i.details_id
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE +i.library_id = @library_id AND +i.user_id = @user_id AND i.id IN (sqlc.slice(ids));

-- name: CopyIndexedItemVectors :exec
-- For each [item_id, details_id, content_hash] of a JSON array: when the
-- item still links to those details and the vector search reads for it was
-- made from a document with that hash, the item's details get a copy of
-- that vector. The document did not change, so nothing is embedded.
INSERT INTO item_vectors (details_id, fingerprint, content_hash, vector, created_at)
SELECT i.details_id, v.fingerprint, v.content_hash, v.vector, @now
FROM json_each(CAST(@refs AS TEXT)) j
JOIN library_items i ON i.id = json_extract(j.value, '$[0]')
JOIN tenant_users t ON t.id = i.user_id
JOIN item_vectors v ON v.details_id = i.indexed_details_id AND v.fingerprint = @fingerprint
WHERE +i.library_id = @library_id AND +i.user_id = @user_id
  AND i.details_id = json_extract(j.value, '$[1]') AND v.content_hash = json_extract(j.value, '$[2]')
ON CONFLICT (details_id, fingerprint) DO NOTHING;

-- name: ListItemsMissingVector :many
-- Those of these items of the library whose details have no vector for the
-- model. The list of IDs comes last: its placeholders are numbered after
-- every other parameter.
SELECT i.id
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE +i.library_id = @library_id AND +i.user_id = @user_id
  AND NOT EXISTS (SELECT 1 FROM item_vectors v WHERE v.details_id = i.details_id AND v.fingerprint = @fingerprint)
  AND i.id IN (sqlc.slice(ids));

-- name: InsertItemVector :exec
-- Saves the vector of the details the item links to, if it still links to
-- @details_id and they have none. A vector is written once: the same
-- details and model always give the same one.
INSERT INTO item_vectors (details_id, fingerprint, content_hash, vector, created_at)
SELECT i.details_id, @fingerprint, @content_hash, @vector, @now
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.id = @item_id AND i.library_id = @library_id AND i.user_id = @user_id
  AND i.details_id = CAST(@details_id AS INTEGER)
ON CONFLICT (details_id, fingerprint) DO NOTHING;

-- name: DeleteEmbeddingIndexInState :exec
DELETE FROM library_embedding_indexes
WHERE library_id = @library_id AND user_id = @user_id AND state = @state;

-- name: CreateEmbeddingIndex :execrows
INSERT INTO library_embedding_indexes (id, user_id, library_id, fingerprint, state, items_total, items_embedded, created_at, updated_at)
SELECT @id, l.user_id, l.id, @fingerprint, 'building', @items_total, @items_embedded, @now, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id;

-- name: GetEmbeddingIndex :one
SELECT x.*
FROM library_embedding_indexes x
JOIN tenant_users t ON t.id = x.user_id
WHERE x.id = @id AND x.user_id = @user_id;

-- name: GetReadyEmbeddingIndex :one
SELECT x.*
FROM library_embedding_indexes x
JOIN tenant_users t ON t.id = x.user_id
WHERE x.library_id = @library_id AND x.user_id = @user_id AND x.state = 'ready';

-- name: AddEmbeddingIndexProgress :execrows
UPDATE library_embedding_indexes
SET items_embedded = items_embedded + @embedded, updated_at = @now
WHERE id = @id AND user_id = @user_id AND state = 'building';

-- name: PublishEmbeddingIndex :execrows
UPDATE library_embedding_indexes
SET state = 'ready', updated_at = @now, ready_at = @now
WHERE id = @id AND user_id = @user_id AND state = 'building';

-- name: ReleaseIndexedItems :exec
-- Search goes back to reading the vector of the current details of each
-- item of the library that a sync moved to other details, where the model
-- now has one, and lets go of the earlier details of soft-deleted items.
UPDATE library_items SET indexed_details_id = NULL
WHERE library_id = @library_id AND +user_id = @user_id AND indexed_details_id IS NOT NULL
  AND (deleted_at IS NOT NULL
       OR EXISTS (SELECT 1 FROM item_vectors v
                  WHERE v.details_id = library_items.details_id AND v.fingerprint = @fingerprint));

-- name: DeleteDeletedItemVectors :exec
-- Drops the vectors of the details of the library's soft-deleted items,
-- unless a live item still links to them or search still reads them.
DELETE FROM item_vectors
WHERE item_vectors.details_id IN (SELECT i.details_id FROM library_items i
                                  WHERE i.library_id = @library_id AND +i.user_id = @user_id AND i.deleted_at IS NOT NULL)
  AND NOT EXISTS (SELECT 1 FROM library_items o
                  WHERE o.details_id = item_vectors.details_id AND o.deleted_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM library_items o WHERE o.indexed_details_id = item_vectors.details_id);

-- name: DeleteUnusedItemVectors :execrows
-- Clean-up of shared rows after a library changed its embed model: deletes
-- the vectors of models that no index of a library holding an item of
-- those details is for. It reads nothing.
DELETE FROM item_vectors
WHERE NOT EXISTS (SELECT 1 FROM library_items i
                  JOIN library_embedding_indexes x ON x.library_id = i.library_id AND x.user_id = i.user_id
                  WHERE i.details_id = item_vectors.details_id AND x.fingerprint = item_vectors.fingerprint)
  AND NOT EXISTS (SELECT 1 FROM library_items i
                  JOIN library_embedding_indexes x ON x.library_id = i.library_id AND x.user_id = i.user_id
                  WHERE i.indexed_details_id = item_vectors.details_id AND x.fingerprint = item_vectors.fingerprint);

-- name: GetEmbeddingIndexInState :one
SELECT x.*
FROM library_embedding_indexes x
JOIN tenant_users t ON t.id = x.user_id
WHERE x.library_id = @library_id AND x.user_id = @user_id AND x.state = @state;

-- name: ListLibraryEmbeddings :many
-- The vectors search reads for the library's live items, once the library
-- has a ready index for the model: those of each item's details, or of its
-- earlier details while it waits for an index run. It walks the items in
-- the order of their details rows, which is the order the vectors are
-- stored in, so they are read front to back: the unary + keeps SQLite on
-- the index by details, which also names the library, so other libraries'
-- items are passed over without reading them. Ordering by item here would
-- copy every vector through a temporary b-tree; the caller sorts.
SELECT i.id AS item_id, v.content_hash, v.vector
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
JOIN library_embedding_indexes x ON x.library_id = i.library_id AND x.user_id = i.user_id
    AND x.state = 'ready' AND x.fingerprint = @fingerprint
JOIN item_vectors v ON v.details_id = COALESCE(i.indexed_details_id, i.details_id) AND v.fingerprint = x.fingerprint
WHERE +i.library_id = @library_id AND +i.user_id = @user_id AND i.deleted_at IS NULL
ORDER BY i.details_id;

-- name: SumEmbeddingIndexItemsByState :many
-- Instance-wide, for the metrics endpoint: no user's data, only counts.
SELECT state, CAST(SUM(items_total) AS INTEGER) AS items_total, CAST(SUM(items_embedded) AS INTEGER) AS items_embedded
FROM library_embedding_indexes
GROUP BY state ORDER BY state;
