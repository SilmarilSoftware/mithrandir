-- AI settings: the model providers an admin configured and the provider and
-- model picked for each role. These are instance settings, so rows carry no
-- user_id; only the admin scope reads or changes them. API keys are sealed
-- with the deployment key and bound to their provider row.

-- +goose Up
CREATE TABLE ai_providers (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    type TEXT NOT NULL CHECK (type IN ('openai_compatible', 'ollama', 'anthropic', 'google')),
    name TEXT NOT NULL CHECK (name <> ''),
    base_url TEXT NOT NULL DEFAULT '',
    api_key_sealed BLOB CHECK (api_key_sealed IS NULL OR length(api_key_sealed) > 0),
    supports_tools INTEGER NOT NULL DEFAULT 0 CHECK (supports_tools IN (0, 1)),
    supports_json_schema INTEGER NOT NULL DEFAULT 0 CHECK (supports_json_schema IN (0, 1)),
    supports_streaming INTEGER NOT NULL DEFAULT 0 CHECK (supports_streaming IN (0, 1)),
    context_tokens INTEGER NOT NULL DEFAULT 0 CHECK (context_tokens >= 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

-- A provider picked for a role cannot be deleted until the role moves.
CREATE TABLE ai_role_models (
    role TEXT PRIMARY KEY CHECK (role IN ('chat', 'categorize', 'embed')),
    provider_id TEXT NOT NULL REFERENCES ai_providers (id) ON DELETE RESTRICT,
    model TEXT NOT NULL CHECK (model <> ''),
    updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX idx_ai_role_models_provider ON ai_role_models (provider_id);

-- +goose Down
DROP TABLE ai_role_models;
DROP TABLE ai_providers;
