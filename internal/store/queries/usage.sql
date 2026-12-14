-- Usage report queries, for the admin's Settings > Usage page. They cross
-- tenants, so each one names the acting user as @admin_id and returns nothing
-- unless that user is an active admin. They return counts and names, never a
-- prompt, a reply or a film. A period is [@since, @until), split into buckets
-- @bucket_ms long counted back from @until: bucket 0 is the latest.

-- name: AdminUsageUsers :many
-- Every user, with counts of their chats and of the collections and
-- playlists Mithrandir manages for them.
SELECT u.id, u.username, u.display_name, u.role, u.status,
    CAST((SELECT count(*) FROM chat_conversations c WHERE c.user_id = u.id) AS INTEGER) AS chats,
    CAST((SELECT count(*) FROM managed_outputs o
        WHERE o.user_id = u.id AND o.deleted_at IS NULL AND o.kind = 'collection') AS INTEGER) AS collections,
    CAST((SELECT count(*) FROM managed_outputs o
        WHERE o.user_id = u.id AND o.deleted_at IS NULL AND o.kind = 'playlist') AS INTEGER) AS playlists,
    CAST((SELECT count(*) FROM managed_outputs o
        WHERE o.user_id = u.id AND o.deleted_at IS NULL AND o.auto_apply = 1) AS INTEGER) AS auto_apply
FROM users u
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY u.created_at, u.id;

-- name: AdminUsageConnections :many
-- Every user's Plex servers and their role on each.
SELECT c.user_id, c.machine_identifier, c.role
FROM plex_connections c
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY c.user_id, c.machine_identifier;

-- name: AdminUsageLibraries :many
-- Every user's turned-on libraries that Plex still has, with their films
-- and the films their published search index holds. Films are the count
-- the library's last finished sync saved for browsing, so no item is read.
SELECT l.user_id, c.machine_identifier, l.section_key,
    CAST(coalesce((SELECT f.items FROM library_filters f
        WHERE f.library_id = l.id AND f.user_id = l.user_id AND f.kind = 'all' AND f.value = ''), 0) AS INTEGER) AS films,
    CAST(coalesce((SELECT x.items_embedded FROM library_embedding_indexes x
        WHERE x.library_id = l.id AND x.user_id = l.user_id AND x.state = 'ready'), 0) AS INTEGER) AS searchable
FROM libraries l
JOIN plex_connections c ON c.id = l.connection_id
WHERE l.enabled = 1 AND l.gone_at IS NULL
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY l.user_id, l.id;

-- name: AdminUsageChatStarts :many
-- Conversations started in the period, by bucket and by where they were
-- started: a collection's page, a film's page, or a new chat.
SELECT CAST((@until - c.created_at - 1) / @bucket_ms AS INTEGER) AS bucket,
    CAST(CASE WHEN c.seed_output_id IS NOT NULL THEN 'collection'
              WHEN c.seed_item_id IS NOT NULL THEN 'film'
              ELSE 'new' END AS TEXT) AS started_from,
    CAST(count(*) AS INTEGER) AS chats
FROM chat_conversations c
WHERE c.created_at >= @since AND c.created_at < @until
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
GROUP BY bucket, started_from
ORDER BY bucket, started_from;

-- name: AdminUsageChatTurns :many
-- Messages sent in chat in the period, by bucket: each is one chat.turn job,
-- counted when it was queued. Runs are found through each user's index of
-- them by time.
SELECT CAST((@until - j.created_at - 1) / @bucket_ms AS INTEGER) AS bucket,
    CAST(count(*) AS INTEGER) AS turns
FROM users u
JOIN job_runs j ON j.user_id = u.id AND j.created_at >= @since AND j.created_at < @until
WHERE j.type = 'chat.turn'
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
GROUP BY bucket
ORDER BY bucket;

-- name: AdminUsageModelCalls :many
-- Model calls in the period by bucket, provider and model.
SELECT CAST((@until - u.created_at - 1) / @bucket_ms AS INTEGER) AS bucket,
    p.name AS provider_name, u.model,
    CAST(count(*) AS INTEGER) AS calls,
    CAST(sum(1 - u.ok) AS INTEGER) AS failed_calls,
    CAST(sum(u.input_tokens) AS INTEGER) AS input_tokens,
    CAST(sum(u.output_tokens) AS INTEGER) AS output_tokens,
    CAST(sum(u.cache_read_tokens) AS INTEGER) AS cache_read_tokens
FROM ai_usage u
JOIN ai_providers p ON p.id = u.provider_id
WHERE u.created_at >= @since AND u.created_at < @until
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
GROUP BY bucket, u.provider_id, u.model
ORDER BY bucket, p.name, u.model;

-- name: AdminUsageVectors :many
-- The stored vectors of each embedding model: how many, the size of one,
-- and whether a published search index uses them. Counts only: it reads no
-- vector and no film.
SELECT v.fingerprint, CAST(count(*) AS INTEGER) AS vectors,
    CAST(coalesce((SELECT length(w.vector) FROM item_vectors w WHERE w.fingerprint = v.fingerprint LIMIT 1), 0) AS INTEGER) AS vector_bytes,
    CAST(EXISTS (SELECT 1 FROM library_embedding_indexes x
        WHERE x.fingerprint = v.fingerprint AND x.state = 'ready') AS INTEGER) AS in_use
FROM item_vectors v
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
GROUP BY v.fingerprint
ORDER BY v.fingerprint;
