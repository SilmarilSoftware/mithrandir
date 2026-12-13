-- Plex connection queries. Every query joins tenant_users and filters by
-- @user_id; the Go Tenant type is the only caller that supplies it.

-- name: UpsertPlexConnection :execrows
-- A reconnect keeps the row's ID, which the sealed token is bound to, so it
-- only updates a row whose ID the caller already knows.
INSERT INTO plex_connections (id, user_id, machine_identifier, name, role, base_url, endpoint_kind, server_token_sealed, verified_at, created_at, updated_at)
SELECT @id, t.id, @machine_identifier, @name, @role, @base_url, @endpoint_kind, @server_token_sealed, @verified_at, @now, @now
FROM tenant_users t
WHERE t.id = @user_id
ON CONFLICT (user_id, machine_identifier) DO UPDATE SET
    name = excluded.name,
    role = excluded.role,
    base_url = excluded.base_url,
    endpoint_kind = excluded.endpoint_kind,
    server_token_sealed = excluded.server_token_sealed,
    verified_at = excluded.verified_at,
    updated_at = excluded.updated_at
WHERE plex_connections.id = excluded.id;

-- name: GetPlexConnection :one
SELECT c.*
FROM plex_connections c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.id = @id AND c.user_id = @user_id;

-- name: GetPlexConnectionByMachine :one
SELECT c.*
FROM plex_connections c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.machine_identifier = @machine_identifier AND c.user_id = @user_id;

-- name: ListPlexConnections :many
SELECT c.*
FROM plex_connections c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.user_id = @user_id
ORDER BY c.name, c.id;

-- name: DeleteConnectionItems :execrows
-- Deletes up to @lim items of the user's libraries on one connection, with
-- everything that hangs off each item, so a disconnect can empty a large
-- library a batch per transaction before it deletes the connection.
DELETE FROM library_items
WHERE id IN (
    SELECT i.id
    FROM libraries l
    JOIN tenant_users t ON t.id = l.user_id
    JOIN library_items i ON i.library_id = l.id AND +i.user_id = l.user_id
    WHERE l.connection_id = @connection_id AND l.user_id = @user_id
    LIMIT @lim);

-- name: DeletePlexConnection :execrows
-- Deletes the user's connection and, through ON DELETE CASCADE, its
-- libraries and everything under them: proposals, chats, managed outputs,
-- indexes, playlists and collections as Mithrandir recorded them.
DELETE FROM plex_connections
WHERE plex_connections.id = @id AND plex_connections.user_id = @user_id
  AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = @user_id);
