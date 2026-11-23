-- name: GetAppSettings :one
SELECT plex_client_identifier, created_at, updated_at
FROM app_settings
WHERE id = 1;

-- name: UpsertAppSettings :exec
INSERT INTO app_settings (id, plex_client_identifier, created_at, updated_at)
VALUES (1, @plex_client_identifier, @now, @now)
ON CONFLICT (id) DO UPDATE SET
    plex_client_identifier = excluded.plex_client_identifier,
    updated_at = excluded.updated_at;
