-- Semantic index queries. Every query is scoped to @user_id; reads join
-- tenant_users, and embeddings reach their library through library_items.

-- name: ListEmbeddingHashes :many
SELECT e.item_id, e.content_hash
FROM library_item_embeddings e
JOIN library_items i ON i.id = e.item_id AND i.user_id = e.user_id
JOIN tenant_users t ON t.id = e.user_id
WHERE i.library_id = @library_id AND e.user_id = @user_id AND e.fingerprint = @fingerprint;

-- name: UpsertItemEmbedding :execrows
-- An item outside the library or the user's catalog inserts nothing.
INSERT INTO library_item_embeddings (item_id, user_id, fingerprint, content_hash, vector, created_at, updated_at)
SELECT i.id, i.user_id, @fingerprint, @content_hash, @vector, @now, @now
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.id = @item_id AND i.library_id = @library_id AND i.user_id = @user_id
ON CONFLICT (item_id, fingerprint) DO UPDATE SET
    content_hash = excluded.content_hash,
    vector = excluded.vector,
    updated_at = excluded.updated_at;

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

-- name: DeleteOtherFingerprintEmbeddings :exec
-- Drops the library's embeddings for every model but the published one.
DELETE FROM library_item_embeddings
WHERE library_item_embeddings.user_id = @user_id AND library_item_embeddings.fingerprint <> @fingerprint
    AND EXISTS (SELECT 1 FROM library_items i
                WHERE i.id = library_item_embeddings.item_id AND i.user_id = library_item_embeddings.user_id
                    AND i.library_id = @library_id);

-- name: DeleteDeletedItemEmbeddings :exec
-- Drops the embeddings of the library's soft-deleted items.
DELETE FROM library_item_embeddings
WHERE library_item_embeddings.user_id = @user_id
    AND EXISTS (SELECT 1 FROM library_items i
                WHERE i.id = library_item_embeddings.item_id AND i.user_id = library_item_embeddings.user_id
                    AND i.library_id = @library_id AND i.deleted_at IS NOT NULL);

-- name: GetEmbeddingIndexInState :one
SELECT x.*
FROM library_embedding_indexes x
JOIN tenant_users t ON t.id = x.user_id
WHERE x.library_id = @library_id AND x.user_id = @user_id AND x.state = @state;

-- name: ListLibraryEmbeddings :many
-- The vectors of the library's live items for one model.
SELECT e.item_id, e.content_hash, e.vector
FROM library_item_embeddings e
JOIN library_items i ON i.id = e.item_id AND i.user_id = e.user_id
JOIN tenant_users t ON t.id = e.user_id
WHERE i.library_id = @library_id AND e.user_id = @user_id AND e.fingerprint = @fingerprint
  AND i.deleted_at IS NULL
ORDER BY e.item_id;

-- name: SumEmbeddingIndexItemsByState :many
-- Instance-wide, for the metrics endpoint: no user's data, only counts.
SELECT state, CAST(SUM(items_total) AS INTEGER) AS items_total, CAST(SUM(items_embedded) AS INTEGER) AS items_embedded
FROM library_embedding_indexes
GROUP BY state ORDER BY state;
