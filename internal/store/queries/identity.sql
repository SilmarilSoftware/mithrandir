-- Identity queries. Every query on a tenant-owned row joins tenant_users and
-- filters by @user_id; the Go Tenant type is the only caller that supplies it.

-- name: CreateUser :one
INSERT INTO users (id, plex_uuid, username, display_name, email, avatar_url, role, created_at, updated_at)
VALUES (@id, @plex_uuid, @username, @display_name, @email, @avatar_url, @role, @now, @now)
RETURNING *;

-- name: GetUserByPlexUUID :one
SELECT * FROM users WHERE plex_uuid = @plex_uuid;

-- name: GetTenantUser :one
SELECT u.*
FROM users u
JOIN tenant_users t ON t.id = u.id
WHERE u.id = @user_id;

-- name: DisableUser :execrows
UPDATE users
SET status = 'disabled', disabled_at = @now, updated_at = @now
WHERE id = @id AND status = 'active';

-- name: RevokeUserSessions :exec
UPDATE auth_sessions SET revoked_at = @now
WHERE user_id = @user_id AND revoked_at IS NULL;

-- name: UpsertPlexCredential :execrows
INSERT INTO plex_credentials (id, user_id, account_token_sealed, verified_at, created_at, updated_at)
SELECT @id, t.id, @account_token_sealed, @verified_at, @now, @now
FROM tenant_users t
WHERE t.id = @user_id
ON CONFLICT (user_id) DO UPDATE SET
    account_token_sealed = excluded.account_token_sealed,
    verified_at = excluded.verified_at,
    updated_at = excluded.updated_at;

-- name: GetPlexCredential :one
SELECT c.*
FROM plex_credentials c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.user_id = @user_id;

-- name: CreateSession :execrows
INSERT INTO auth_sessions (id, user_id, token_hash, csrf_sealed, last_seen_at, idle_expires_at, absolute_expires_at, created_at)
SELECT @id, t.id, @token_hash, @csrf_sealed, @now, @idle_expires_at, @absolute_expires_at, @now
FROM tenant_users t
WHERE t.id = @user_id;

-- name: GetSession :one
SELECT s.*
FROM auth_sessions s
JOIN tenant_users t ON t.id = s.user_id
WHERE s.id = @id AND s.user_id = @user_id;

-- name: GetLiveSessionByTokenHash :one
SELECT s.*
FROM auth_sessions s
JOIN tenant_users t ON t.id = s.user_id
WHERE s.token_hash = @token_hash
  AND s.revoked_at IS NULL
  AND s.idle_expires_at > @now
  AND s.absolute_expires_at > @now;

-- name: TouchSession :execrows
UPDATE auth_sessions SET last_seen_at = @now, idle_expires_at = MIN(CAST(@idle_expires_at AS INTEGER), absolute_expires_at)
WHERE auth_sessions.id = @id
  AND auth_sessions.user_id = @user_id
  AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = @user_id)
  AND auth_sessions.revoked_at IS NULL;

-- name: RevokeSession :execrows
UPDATE auth_sessions SET revoked_at = @now
WHERE auth_sessions.id = @id
  AND auth_sessions.user_id = @user_id
  AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = @user_id)
  AND auth_sessions.revoked_at IS NULL;

-- name: CreateInvitation :one
INSERT INTO invitations (id, capability_hash, kind, granted_role, created_by_user_id, expires_at, created_at)
VALUES (@id, @capability_hash, @kind, @granted_role, @created_by_user_id, @expires_at, @now)
RETURNING *;

-- name: GetInvitation :one
SELECT i.*
FROM invitations i
JOIN tenant_users t ON t.id = i.created_by_user_id
WHERE i.id = @id AND i.created_by_user_id = @user_id;

-- name: GetInvitationByCapabilityHash :one
SELECT * FROM invitations WHERE capability_hash = @capability_hash;

-- name: RevokeInvitation :execrows
UPDATE invitations SET revoked_at = @now
WHERE invitations.id = @id
  AND invitations.created_by_user_id = @user_id
  AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = @user_id)
  AND invitations.revoked_at IS NULL AND invitations.consumed_at IS NULL;

-- name: CreateAuthFlow :one
INSERT INTO auth_flows (id, state_hash, kind, invitation_id, plex_pin_id, plex_pin_code_sealed, return_path, expires_at, created_at)
VALUES (@id, @state_hash, @kind, @invitation_id, @plex_pin_id, @plex_pin_code_sealed, @return_path, @expires_at, @now)
RETURNING *;

-- name: GetLiveAuthFlowByStateHash :one
SELECT * FROM auth_flows
WHERE state_hash = @state_hash AND consumed_at IS NULL AND expires_at > @now;

-- name: ConsumeAuthFlow :execrows
UPDATE auth_flows SET consumed_at = @now
WHERE id = @id AND consumed_at IS NULL AND expires_at > @now;

-- name: HasUsers :one
SELECT EXISTS (SELECT 1 FROM users) AS has_users;

-- name: RevokeOpenSetupInvitations :exec
UPDATE invitations SET revoked_at = @now
WHERE kind = 'setup' AND consumed_at IS NULL AND revoked_at IS NULL;

-- name: ConsumeSetupInvitation :one
UPDATE invitations SET consumed_at = @now
WHERE capability_hash = @capability_hash
  AND kind = 'setup'
  AND consumed_at IS NULL
  AND revoked_at IS NULL
  AND expires_at > @now
  AND NOT EXISTS (SELECT 1 FROM users)
RETURNING id;

-- name: SetInvitationClaimedBy :exec
UPDATE invitations SET claimed_by_user_id = @user_id WHERE id = @id;

-- name: GetLiveSetupInvitation :one
SELECT * FROM invitations
WHERE capability_hash = @capability_hash
  AND kind = 'setup'
  AND consumed_at IS NULL
  AND revoked_at IS NULL
  AND expires_at > @now
  AND NOT EXISTS (SELECT 1 FROM users);

-- name: ConsumeInvitation :one
UPDATE invitations SET consumed_at = @now
WHERE invitations.id = @id
  AND invitations.kind = @kind
  AND invitations.consumed_at IS NULL
  AND invitations.revoked_at IS NULL
  AND invitations.expires_at > @now
  AND (invitations.kind <> 'setup' OR NOT EXISTS (SELECT 1 FROM users))
RETURNING granted_role;

-- name: GetLiveMemberInvitation :one
SELECT * FROM invitations
WHERE capability_hash = @capability_hash
  AND kind = 'member'
  AND consumed_at IS NULL
  AND revoked_at IS NULL
  AND expires_at > @now;

-- name: RecordUserLogin :exec
UPDATE users SET last_login_at = @now, updated_at = @now WHERE id = @id;

-- name: DeletePlexCredential :exec
DELETE FROM plex_credentials WHERE user_id = @user_id;

-- name: CountLiveAuthFlows :one
SELECT COUNT(*) FROM auth_flows
WHERE consumed_at IS NULL AND expires_at > @now;

-- name: DeleteStaleAuthFlows :execrows
DELETE FROM auth_flows
WHERE expires_at < @before OR consumed_at < @before;

-- name: DeleteStaleSessions :execrows
DELETE FROM auth_sessions
WHERE idle_expires_at < @before OR absolute_expires_at < @before OR revoked_at < @before;

-- name: DeleteStaleInvitations :execrows
DELETE FROM invitations
WHERE expires_at < @before OR consumed_at < @before OR revoked_at < @before;
