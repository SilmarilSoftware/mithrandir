-- Usage history: what Settings > Usage records beyond the app's own rows
-- (migration 0055), and how long it is kept. None of it is scoped to a
-- person: it counts work on the whole instance, and only an admin reads it.

-- name: GetUsageRetention :one
SELECT usage_retention_days FROM instance_settings WHERE id = 1;

-- name: AdminGetUsageRetention :one
-- The retention as an admin reads it: no row unless @admin_id is still an
-- admin, and -1 when no settings row exists yet.
SELECT CAST(coalesce((SELECT usage_retention_days FROM instance_settings WHERE id = 1), -1) AS INTEGER) AS usage_retention_days
FROM tenant_users a
WHERE a.id = @admin_id AND a.role = 'admin';

-- name: AdminSetUsageRetention :execrows
INSERT INTO instance_settings (id, usage_retention_days, updated_at)
SELECT 1, @usage_retention_days, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (id) DO UPDATE SET
    usage_retention_days = excluded.usage_retention_days,
    updated_at = excluded.updated_at;

-- name: CountUsage :exec
-- Adds amount to the count of kind in the hour.
INSERT INTO usage_counts (hour, kind, n)
VALUES (@hour, @kind, @amount)
ON CONFLICT (hour, kind, provider, model) DO UPDATE SET n = n + excluded.n;

-- name: PruneAIUsage :execrows
DELETE FROM ai_usage WHERE created_at < @before;

-- name: PruneUsageCounts :execrows
DELETE FROM usage_counts WHERE hour < @before;

-- name: PruneUserActivity :execrows
-- Walks each person's hours through the primary key.
DELETE FROM user_activity WHERE user_id IN (SELECT id FROM users) AND hour < @before;

-- name: AdminUsagePlexCounts :many
-- Plex webhook events and films written to Plex in the period, by bucket.
SELECT CAST((@until - c.hour - 1) / @bucket_ms AS INTEGER) AS bucket, c.kind,
    CAST(sum(c.n) AS INTEGER) AS n
FROM usage_counts c
WHERE c.hour >= @since AND c.hour < @until AND c.kind IN ('plex_webhook', 'plex_added', 'plex_removed')
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
GROUP BY bucket, c.kind;
