-- name: AdminSavePlexWebhook :execrows
INSERT INTO plex_webhook (id, user_id, secret_sealed, last_event_at, created_at, updated_at)
SELECT 1, @admin_id, @secret_sealed, NULL, @now, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (id) DO UPDATE SET
    user_id = excluded.user_id,
    secret_sealed = excluded.secret_sealed,
    last_event_at = NULL,
    updated_at = excluded.updated_at;

-- name: AdminGetPlexWebhook :one
SELECT w.user_id, w.secret_sealed, w.last_event_at, w.created_at, w.updated_at
FROM plex_webhook w
WHERE w.id = 1
    AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: GetPlexWebhook :one
SELECT w.user_id, w.secret_sealed, w.last_event_at, w.created_at, w.updated_at
FROM plex_webhook w
JOIN tenant_users u ON u.id = w.user_id AND u.role = 'admin'
WHERE w.id = 1;

-- name: TouchPlexWebhook :exec
UPDATE plex_webhook SET last_event_at = CAST(@now AS INTEGER) WHERE id = 1;
