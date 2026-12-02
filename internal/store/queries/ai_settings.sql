-- AI settings queries. The admin ones name the acting user as @admin_id and
-- do nothing unless that user is an active admin. The bootstrap ones run at
-- startup, with no user, and only on an instance with no provider yet.

-- name: AdminListAIProviders :many
SELECT p.*
FROM ai_providers p
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY p.name, p.id;

-- name: AdminGetAIProvider :one
SELECT p.*
FROM ai_providers p
WHERE p.id = @id
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: AdminCreateAIProvider :execrows
INSERT INTO ai_providers (id, type, name, base_url, api_key_sealed, supports_tools, supports_json_schema, supports_streaming, context_tokens, monthly_token_cap, created_at, updated_at)
SELECT @id, @type, @name, @base_url, @api_key_sealed, @supports_tools, @supports_json_schema, @supports_streaming, @context_tokens, @monthly_token_cap, @now, @now
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: AdminUpdateAIProvider :execrows
UPDATE ai_providers
SET type = @type, name = @name, base_url = @base_url, api_key_sealed = @api_key_sealed,
    supports_tools = @supports_tools, supports_json_schema = @supports_json_schema,
    supports_streaming = @supports_streaming, context_tokens = @context_tokens,
    monthly_token_cap = @monthly_token_cap, updated_at = @now
WHERE ai_providers.id = @id
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: AdminDeleteAIProvider :execrows
-- A provider still picked for a role is kept; the caller tells the cases apart.
DELETE FROM ai_providers
WHERE ai_providers.id = @id
  AND NOT EXISTS (SELECT 1 FROM ai_role_models r WHERE r.provider_id = @id)
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: AdminListAIRoleModels :many
SELECT r.*
FROM ai_role_models r
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY r.role;

-- name: AdminSetAIRoleModel :execrows
INSERT INTO ai_role_models (role, provider_id, model, updated_at)
SELECT @role, p.id, @model, @now
FROM ai_providers p
WHERE p.id = @provider_id
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (role) DO UPDATE SET
    provider_id = excluded.provider_id,
    model = excluded.model,
    updated_at = excluded.updated_at;

-- name: BootstrapAIProvider :execrows
INSERT INTO ai_providers (id, type, name, base_url, api_key_sealed, supports_tools, supports_json_schema, supports_streaming, context_tokens, monthly_token_cap, created_at, updated_at)
SELECT @id, @type, @name, @base_url, @api_key_sealed, @supports_tools, @supports_json_schema, @supports_streaming, @context_tokens, @monthly_token_cap, @now, @now
WHERE NOT EXISTS (SELECT 1 FROM ai_providers);

-- name: BootstrapAIRoleModel :exec
INSERT INTO ai_role_models (role, provider_id, model, updated_at)
VALUES (@role, @provider_id, @model, @now);

-- name: BootstrapAIRolePicked :one
SELECT EXISTS (SELECT 1 FROM ai_role_models WHERE role = @role);

-- name: BootstrapAIProviderOfType :many
SELECT id FROM ai_providers WHERE type = @type ORDER BY created_at, id LIMIT 1;

-- name: BootstrapAddAIProvider :exec
INSERT INTO ai_providers (id, type, name, base_url, api_key_sealed, supports_tools, supports_json_schema, supports_streaming, context_tokens, monthly_token_cap, created_at, updated_at)
VALUES (@id, @type, @name, @base_url, @api_key_sealed, @supports_tools, @supports_json_schema, @supports_streaming, @context_tokens, @monthly_token_cap, @now, @now);

-- name: BootstrapRepointDemoModel :execrows
-- The demo's fake model listens on a new loopback port at every start; this
-- moves the provider demo mode seeded (an OpenAI-compatible host on
-- 127.0.0.1) to the current one.
UPDATE ai_providers
SET base_url = @base_url, updated_at = @now
WHERE type = 'openai_compatible'
  AND base_url LIKE 'http://127.0.0.1:%/v1'
  AND base_url <> @base_url;
