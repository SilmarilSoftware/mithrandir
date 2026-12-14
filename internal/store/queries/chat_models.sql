-- The chat models an admin offers. The admin ones name the acting user as
-- @admin_id and do nothing unless that user is an active admin. A model is
-- the default when the chat role points at its provider and model.

-- name: AdminListChatModels :many
SELECT m.id, m.provider_id, m.model, m.name, m.note, m.created_at, m.updated_at,
    CAST(EXISTS (
        SELECT 1 FROM ai_role_models r
        WHERE r.role = 'chat' AND r.provider_id = m.provider_id AND r.model = m.model
    ) AS INTEGER) AS is_default
FROM chat_models m
WHERE EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ORDER BY m.name COLLATE NOCASE, m.id;

-- name: AdminAddChatModel :one
-- An unknown provider or a model already offered adds nothing, so no row
-- comes back.
INSERT INTO chat_models (provider_id, model, name, note, created_at, updated_at)
SELECT p.id, @model, @name, @note, @now, @now
FROM ai_providers p
WHERE p.id = @provider_id
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (provider_id, model) DO NOTHING
RETURNING id;

-- name: AdminChatModelOffered :one
SELECT EXISTS (
    SELECT 1 FROM chat_models m
    WHERE m.provider_id = @provider_id AND m.model = @model
      AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
);

-- name: AdminUpdateChatModel :execrows
UPDATE chat_models
SET name = @name, note = @note, updated_at = @now
WHERE chat_models.id = @id
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: AdminRemoveChatModel :execrows
-- The default is kept; the caller tells the cases apart.
DELETE FROM chat_models
WHERE chat_models.id = @id
  AND NOT EXISTS (
      SELECT 1 FROM ai_role_models r
      WHERE r.role = 'chat' AND r.provider_id = chat_models.provider_id AND r.model = chat_models.model
  )
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: AdminMakeChatModelDefault :execrows
INSERT INTO ai_role_models (role, provider_id, model, updated_at)
SELECT 'chat', m.provider_id, m.model, @now
FROM chat_models m
WHERE m.id = @id
  AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin')
ON CONFLICT (role) DO UPDATE SET
    provider_id = excluded.provider_id,
    model = excluded.model,
    updated_at = excluded.updated_at;

-- The rest serve chat. A person (@user_id, active) sees the offered models,
-- picks one, and their messages go to their pick, else the default.

-- name: ListChatModelChoices :many
SELECT m.id, m.name, m.note, p.name AS provider_name, p.type AS provider_type, p.base_url AS provider_base_url,
    CAST(r.role IS NOT NULL AS INTEGER) AS is_default,
    CAST(k.user_id IS NOT NULL AS INTEGER) AS is_picked
FROM chat_models m
JOIN ai_providers p ON p.id = m.provider_id
JOIN tenant_users t ON t.id = @user_id
LEFT JOIN ai_role_models r ON r.role = 'chat' AND r.provider_id = m.provider_id AND r.model = m.model
LEFT JOIN chat_model_picks k ON k.user_id = t.id AND k.chat_model_id = m.id
ORDER BY m.name COLLATE NOCASE, m.id;

-- name: PickChatModel :execrows
INSERT INTO chat_model_picks (user_id, chat_model_id, updated_at)
SELECT t.id, m.id, @now
FROM chat_models m
JOIN tenant_users t ON t.id = @user_id
WHERE m.id = @id
ON CONFLICT (user_id) DO UPDATE SET
    chat_model_id = excluded.chat_model_id,
    updated_at = excluded.updated_at;

-- name: GetChatModelForUser :one
-- The person's pick, else the default.
SELECT m.provider_id, m.model, m.name
FROM chat_models m
JOIN tenant_users t ON t.id = @user_id
LEFT JOIN chat_model_picks k ON k.user_id = t.id AND k.chat_model_id = m.id
LEFT JOIN ai_role_models r ON r.role = 'chat' AND r.provider_id = m.provider_id AND r.model = m.model
WHERE k.user_id IS NOT NULL OR r.role IS NOT NULL
ORDER BY k.user_id IS NULL
LIMIT 1;

-- name: GetOfferedChatProvider :one
-- The provider of a model still offered for chat, for a chat turn.
SELECT p.*
FROM ai_providers p
JOIN chat_models m ON m.provider_id = p.id
WHERE p.id = @provider_id AND m.model = @model;
