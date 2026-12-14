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
-- them by time: CROSS JOIN keeps users the outer loop, as SQLite would
-- otherwise scan every run.
SELECT CAST((@until - j.created_at - 1) / @bucket_ms AS INTEGER) AS bucket,
    CAST(count(*) AS INTEGER) AS turns
FROM users u
CROSS JOIN job_runs j ON j.user_id = u.id AND j.created_at >= @since AND j.created_at < @until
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
    CAST(sum(u.cache_read_tokens) AS INTEGER) AS cache_read_tokens,
    CAST(sum(u.failure = 'timeout') AS INTEGER) AS timed_out
FROM ai_usage u
JOIN ai_providers p ON p.id = u.provider_id
WHERE u.created_at >= @since AND u.created_at < @until
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
GROUP BY bucket, u.provider_id, u.model
ORDER BY bucket, p.name, u.model;

-- name: AdminUsageChatReplies :many
-- The finished reply to each message sent in the period, like the
-- messages AdminUsageChatTurns counts: how long the person waited from
-- sending to the end of the reply, and how many tools the chat model asked
-- to call on the way. Sent time, not finished time, picks them, so the
-- (user_id, created_at) index finds them.
SELECT CAST(j.finished_at - j.created_at AS INTEGER) AS took_ms, j.status,
    CAST(coalesce((SELECT sum(x.tool_calls) FROM ai_usage x
        WHERE x.job_run_id = j.id AND x.role = 'chat'), 0) AS INTEGER) AS tool_calls
FROM users u
CROSS JOIN job_runs j ON j.user_id = u.id AND j.created_at >= @since AND j.created_at < @until
WHERE j.type = 'chat.turn' AND j.finished_at IS NOT NULL
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: AdminUsageActivity :many
-- The people active in each bucket of the period, once each, from the
-- hours their sessions were used.
SELECT DISTINCT CAST((@until - h.hour - 1) / @bucket_ms AS INTEGER) AS bucket, h.user_id
FROM users u
CROSS JOIN user_activity h ON h.user_id = u.id AND h.hour >= @since AND h.hour < @until
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY bucket, h.user_id;

-- name: AdminUsageProposals :many
-- Proposals drafted, approved and rejected in the period, by the provider
-- and model that drafted them.
SELECT c.provider, c.model, c.kind, CAST(sum(c.n) AS INTEGER) AS n
FROM usage_counts c
WHERE c.hour >= @since AND c.hour < @until
  AND c.kind IN ('proposal_drafted', 'proposal_approved', 'proposal_rejected')
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
GROUP BY c.provider, c.model, c.kind
ORDER BY c.provider, c.model, c.kind;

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

-- name: AdminUsageSyncs :many
-- Each finished Plex sync queued in the period, with the server it read:
-- a whole server's sync names its connection, one library's sync its
-- library. Picked by created_at, which idx_job_runs_user orders; finished_at
-- has no index.
SELECT c.machine_identifier, c.name AS server_name, j.status,
    CAST(j.finished_at - coalesce(j.started_at, j.created_at) AS INTEGER) AS took_ms,
    CAST(j.finished_at AS INTEGER) AS finished_at
FROM users u
CROSS JOIN job_runs j ON j.user_id = u.id AND j.created_at >= @since AND j.created_at < @until
LEFT JOIN libraries l ON j.type = 'plex.sync_library' AND l.id = CAST(j.payload AS TEXT)
JOIN plex_connections c ON c.id = coalesce(l.connection_id, CAST(j.payload AS TEXT))
WHERE j.type IN ('plex.sync', 'plex.sync_library') AND j.finished_at IS NOT NULL
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY c.machine_identifier;

-- name: AdminUsageChangedInPlex :many
-- Managed collections and playlists that their library's last finished
-- sync, begun after Mithrandir last wrote them, found changed or gone in
-- Plex: they wait for a person to sync from or to Plex. The same test as
-- the output page's drift, on live films only.
SELECT o.kind, CAST(count(*) AS INTEGER) AS outputs
FROM managed_outputs o
JOIN libraries l ON l.id = o.library_id AND l.user_id = o.user_id
LEFT JOIN plex_collections pc ON o.kind = 'collection'
    AND pc.library_id = o.library_id AND pc.rating_key = o.rating_key AND pc.user_id = o.user_id
LEFT JOIN plex_playlists pp ON o.kind = 'playlist'
    AND pp.library_id = o.library_id AND pp.rating_key = o.rating_key AND pp.user_id = o.user_id
WHERE o.deleted_at IS NULL AND l.sync_started_at >= coalesce(o.last_synced_at, 0)
  AND (coalesce(pc.id, pp.id) IS NULL
    OR EXISTS (
        SELECT 1 FROM managed_output_items mi
        JOIN library_items i ON i.id = mi.item_id AND i.user_id = mi.user_id AND i.deleted_at IS NULL
        WHERE mi.output_id = o.id
          AND NOT EXISTS (SELECT 1 FROM plex_collection_items m WHERE m.collection_id = pc.id AND m.item_id = mi.item_id)
          AND NOT EXISTS (SELECT 1 FROM plex_playlist_items e WHERE e.playlist_id = pp.id AND e.item_id = mi.item_id))
    OR EXISTS (
        SELECT 1 FROM plex_collection_items m
        JOIN library_items i ON i.id = m.item_id AND i.user_id = m.user_id AND i.deleted_at IS NULL
        WHERE m.collection_id = pc.id
          AND NOT EXISTS (SELECT 1 FROM managed_output_items mi WHERE mi.output_id = o.id AND mi.item_id = m.item_id))
    OR EXISTS (
        SELECT 1 FROM plex_playlist_items e
        JOIN library_items i ON i.id = e.item_id AND i.user_id = e.user_id AND i.deleted_at IS NULL
        WHERE e.playlist_id = pp.id
          AND NOT EXISTS (SELECT 1 FROM managed_output_items mi WHERE mi.output_id = o.id AND mi.item_id = e.item_id)))
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
GROUP BY o.kind;

-- name: AdminUsageHousekeeping :one
-- Work waiting: the groups of films no auto-categorize run has judged in
-- turned-on libraries, as last counted, and when the last compaction
-- queued in the period finished (0 for none).
SELECT
    CAST(coalesce((SELECT sum(s.unjudged) FROM categorize_summaries s
        JOIN libraries l ON l.id = s.library_id AND l.user_id = s.user_id
        WHERE l.enabled = 1 AND l.gone_at IS NULL
          AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')), 0) AS INTEGER) AS uncategorized,
    CAST(coalesce((SELECT max(j.finished_at) FROM users u
        CROSS JOIN job_runs j ON j.user_id = u.id AND j.created_at >= @since AND j.created_at < @until
        WHERE j.type = 'database.compact' AND j.status = 'succeeded'
          AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')), 0) AS INTEGER) AS compacted_at;
