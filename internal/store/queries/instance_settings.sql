-- name: AdminSetSyncInterval :execrows
INSERT INTO instance_settings (id, sync_interval_seconds, updated_at)
SELECT 1, @sync_interval_seconds, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (id) DO UPDATE SET
    sync_interval_seconds = excluded.sync_interval_seconds,
    updated_at = excluded.updated_at;

-- name: GetSyncInterval :one
SELECT sync_interval_seconds FROM instance_settings WHERE id = 1;
