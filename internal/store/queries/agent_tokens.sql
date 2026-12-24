-- name: CreateAgentToken :execrows
INSERT INTO agent_tokens (id, user_id, name, token_hash, created_at)
SELECT @id, t.id, @name, @token_hash, @now
FROM tenant_users t
WHERE t.id = @user_id
  AND (SELECT count(*) FROM agent_tokens a WHERE a.user_id = @user_id) < CAST(@max_tokens AS INTEGER);

-- name: ListAgentTokens :many
SELECT a.*
FROM agent_tokens a
JOIN tenant_users t ON t.id = a.user_id
WHERE a.user_id = @user_id
ORDER BY a.created_at DESC, a.id;

-- name: GetLiveAgentTokenByHash :one
SELECT sqlc.embed(a), sqlc.embed(u)
FROM agent_tokens a
JOIN tenant_users t ON t.id = a.user_id
JOIN users u ON u.id = a.user_id
JOIN plex_credentials c ON c.user_id = a.user_id
WHERE a.token_hash = @token_hash;

-- name: TouchAgentToken :execrows
UPDATE agent_tokens SET last_used_at = @now
WHERE agent_tokens.id = @id
  AND agent_tokens.user_id = @user_id
  AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = @user_id);

-- name: DeleteAgentToken :execrows
DELETE FROM agent_tokens
WHERE agent_tokens.id = @id
  AND agent_tokens.user_id = @user_id
  AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = @user_id);
