-- name: AdminSetCategorizeAfterSync :execrows
INSERT INTO categorize_settings (id, after_sync, updated_at)
SELECT 1, @after_sync, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (id) DO UPDATE SET
    after_sync = excluded.after_sync,
    updated_at = excluded.updated_at;

-- name: GetCategorizeAfterSync :one
SELECT after_sync FROM categorize_settings WHERE id = 1;

-- name: AdminSetCategorizeBatchSize :execrows
INSERT INTO categorize_settings (id, after_sync, batch_size, updated_at)
SELECT 1, 0, @batch_size, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (id) DO UPDATE SET
    batch_size = excluded.batch_size,
    updated_at = excluded.updated_at;

-- name: GetCategorizeBatchSize :one
SELECT batch_size FROM categorize_settings WHERE id = 1;
