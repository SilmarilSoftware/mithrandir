-- Instance admin queries. Each one names the acting user as @admin_id and
-- does nothing unless that user is an active admin, so the admin check lives
-- in the same statement as the change.

-- name: AdminListUsers :many
SELECT u.*
FROM users u
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY u.created_at, u.id;

-- name: AdminGetUser :one
SELECT u.*
FROM users u
WHERE u.id = @id
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: AdminDisableUser :execrows
-- The last active admin cannot be disabled.
UPDATE users
SET status = 'disabled', disabled_at = @now, updated_at = @now
WHERE users.id = @id
  AND users.status = 'active'
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
  AND (users.role <> 'admin' OR EXISTS (
      SELECT 1 FROM users o WHERE o.role = 'admin' AND o.status = 'active' AND o.id <> @id));

-- name: AdminPurgeUser :execrows
-- Deletes the user and, through ON DELETE CASCADE, everything they own. The
-- last active admin cannot be purged.
DELETE FROM users
WHERE users.id = @id
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
  AND (users.role <> 'admin' OR users.status <> 'active' OR EXISTS (
      SELECT 1 FROM users o WHERE o.role = 'admin' AND o.status = 'active' AND o.id <> @id));

-- name: AdminListOpenInvitations :many
SELECT i.*
FROM invitations i
WHERE i.kind = 'member'
  AND i.consumed_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > @now
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY i.created_at, i.id;

-- name: AdminRevokeInvitation :execrows
UPDATE invitations SET revoked_at = @now
WHERE invitations.id = @id
  AND invitations.kind = 'member'
  AND invitations.consumed_at IS NULL AND invitations.revoked_at IS NULL
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');
