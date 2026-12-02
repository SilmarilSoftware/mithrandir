-- name: AdminSetSyncInterval :execrows
INSERT INTO instance_settings (id, sync_interval_seconds, updated_at)
SELECT 1, @sync_interval_seconds, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (id) DO UPDATE SET
    sync_interval_seconds = excluded.sync_interval_seconds,
    updated_at = excluded.updated_at;

-- name: GetSyncInterval :one
SELECT sync_interval_seconds FROM instance_settings WHERE id = 1;

-- name: AdminSetMetricsEnabled :execrows
INSERT INTO instance_settings (id, metrics_enabled, updated_at)
SELECT 1, @metrics_enabled, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (id) DO UPDATE SET
    metrics_enabled = excluded.metrics_enabled,
    updated_at = excluded.updated_at;

-- name: AdminSetMetricsTokenHash :execrows
INSERT INTO instance_settings (id, metrics_token_hash, updated_at)
SELECT 1, @metrics_token_hash, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (id) DO UPDATE SET
    metrics_token_hash = excluded.metrics_token_hash,
    updated_at = excluded.updated_at;

-- name: GetMetricsSettings :one
SELECT metrics_enabled, metrics_token_hash FROM instance_settings WHERE id = 1;

-- name: AdminSetTrustedProxies :execrows
INSERT INTO instance_settings (id, trusted_proxies, updated_at)
SELECT 1, @trusted_proxies, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (id) DO UPDATE SET
    trusted_proxies = excluded.trusted_proxies,
    updated_at = excluded.updated_at;

-- name: GetTrustedProxies :one
SELECT trusted_proxies FROM instance_settings WHERE id = 1;
