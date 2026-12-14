-- The chat models an admin offers, for people to pick between in chat.
-- Each row is a provider's model with the name and short note people see.
-- The chat role in ai_role_models stays the default: new chats start on it,
-- and auto-categorize and search keep their single pick. Triggers keep the
-- default in the list, so every path that picks a chat model (the admin's
-- settings, demo mode, the bootstrap provider) offers it too, named after
-- the model until an admin renames it. Removing a provider removes the
-- models it offered; the default's provider cannot be removed.
--
-- This is an instance setting, so rows carry no user_id; only the admin
-- scope changes them.

-- +goose Up
CREATE TABLE chat_models (
    -- AUTOINCREMENT: a removed model's ID is never reused, so a stale ID
    -- names nothing rather than another model.
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    provider_id TEXT NOT NULL REFERENCES ai_providers (id) ON DELETE CASCADE,
    model TEXT NOT NULL CHECK (model <> ''),
    name TEXT NOT NULL CHECK (name <> ''),
    note TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (provider_id, model)
) STRICT;

INSERT INTO chat_models (provider_id, model, name, created_at, updated_at)
SELECT provider_id, model, model, updated_at, updated_at
FROM ai_role_models
WHERE role = 'chat';

-- +goose StatementBegin
CREATE TRIGGER chat_models_offer_default_on_insert AFTER INSERT ON ai_role_models
WHEN NEW.role = 'chat'
BEGIN
    INSERT INTO chat_models (provider_id, model, name, created_at, updated_at)
    VALUES (NEW.provider_id, NEW.model, NEW.model, NEW.updated_at, NEW.updated_at)
    ON CONFLICT (provider_id, model) DO NOTHING;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER chat_models_offer_default_on_update AFTER UPDATE OF provider_id, model ON ai_role_models
WHEN NEW.role = 'chat'
BEGIN
    INSERT INTO chat_models (provider_id, model, name, created_at, updated_at)
    VALUES (NEW.provider_id, NEW.model, NEW.model, NEW.updated_at, NEW.updated_at)
    ON CONFLICT (provider_id, model) DO NOTHING;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER chat_models_offer_default_on_update;
DROP TRIGGER chat_models_offer_default_on_insert;
DROP TABLE chat_models;
