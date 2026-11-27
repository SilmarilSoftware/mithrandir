-- Adds the builtin provider type, which runs an embedding model inside
-- Mithrandir (docs/adr/0014-builtin-embedder.md). SQLite cannot change a
-- CHECK constraint in place, so ai_providers is rebuilt. Foreign keys stay on
-- inside goose's transaction, and dropping a parent table deletes its rows
-- first (cascading to ai_usage, refused by ai_role_models), so the two child
-- tables are rebuilt too: copy all three, drop the children, then the
-- parent, and rename. Renaming ai_providers_new rewrites the children's
-- references to the final name.

-- +goose Up
CREATE TABLE ai_providers_new (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    type TEXT NOT NULL CHECK (type IN ('openai_compatible', 'ollama', 'anthropic', 'google', 'builtin')),
    name TEXT NOT NULL CHECK (name <> ''),
    base_url TEXT NOT NULL DEFAULT '',
    api_key_sealed BLOB CHECK (api_key_sealed IS NULL OR length(api_key_sealed) > 0),
    supports_tools INTEGER NOT NULL DEFAULT 0 CHECK (supports_tools IN (0, 1)),
    supports_json_schema INTEGER NOT NULL DEFAULT 0 CHECK (supports_json_schema IN (0, 1)),
    supports_streaming INTEGER NOT NULL DEFAULT 0 CHECK (supports_streaming IN (0, 1)),
    context_tokens INTEGER NOT NULL DEFAULT 0 CHECK (context_tokens >= 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    monthly_token_cap INTEGER NOT NULL DEFAULT 0 CHECK (monthly_token_cap >= 0)
) STRICT;
INSERT INTO ai_providers_new SELECT * FROM ai_providers;
CREATE TABLE ai_role_models_new (
    role TEXT PRIMARY KEY CHECK (role IN ('chat', 'categorize', 'embed')),
    provider_id TEXT NOT NULL REFERENCES ai_providers_new (id) ON DELETE RESTRICT,
    model TEXT NOT NULL CHECK (model <> ''),
    updated_at INTEGER NOT NULL
) STRICT;
INSERT INTO ai_role_models_new SELECT * FROM ai_role_models;
CREATE TABLE ai_usage_new (
    id INTEGER PRIMARY KEY,
    provider_id TEXT NOT NULL REFERENCES ai_providers_new (id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('chat', 'categorize', 'embed', 'test')),
    model TEXT NOT NULL CHECK (model <> ''),
    input_tokens INTEGER NOT NULL CHECK (input_tokens >= 0),
    output_tokens INTEGER NOT NULL CHECK (output_tokens >= 0),
    latency_ms INTEGER NOT NULL CHECK (latency_ms >= 0),
    ok INTEGER NOT NULL CHECK (ok IN (0, 1)),
    created_at INTEGER NOT NULL
) STRICT;
INSERT INTO ai_usage_new SELECT * FROM ai_usage;
DROP TABLE ai_role_models;
DROP TABLE ai_usage;
DROP TABLE ai_providers;
ALTER TABLE ai_providers_new RENAME TO ai_providers;
ALTER TABLE ai_role_models_new RENAME TO ai_role_models;
ALTER TABLE ai_usage_new RENAME TO ai_usage;
CREATE INDEX idx_ai_role_models_provider ON ai_role_models (provider_id);
CREATE INDEX idx_ai_usage_provider_time ON ai_usage (provider_id, created_at);
CREATE INDEX idx_ai_usage_time ON ai_usage (created_at);

-- +goose Down
DELETE FROM ai_role_models WHERE provider_id IN (SELECT id FROM ai_providers WHERE type = 'builtin');
DELETE FROM ai_providers WHERE type = 'builtin';
CREATE TABLE ai_providers_new (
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
    updated_at INTEGER NOT NULL,
    monthly_token_cap INTEGER NOT NULL DEFAULT 0 CHECK (monthly_token_cap >= 0)
) STRICT;
INSERT INTO ai_providers_new SELECT * FROM ai_providers;
CREATE TABLE ai_role_models_new (
    role TEXT PRIMARY KEY CHECK (role IN ('chat', 'categorize', 'embed')),
    provider_id TEXT NOT NULL REFERENCES ai_providers_new (id) ON DELETE RESTRICT,
    model TEXT NOT NULL CHECK (model <> ''),
    updated_at INTEGER NOT NULL
) STRICT;
INSERT INTO ai_role_models_new SELECT * FROM ai_role_models;
CREATE TABLE ai_usage_new (
    id INTEGER PRIMARY KEY,
    provider_id TEXT NOT NULL REFERENCES ai_providers_new (id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('chat', 'categorize', 'embed', 'test')),
    model TEXT NOT NULL CHECK (model <> ''),
    input_tokens INTEGER NOT NULL CHECK (input_tokens >= 0),
    output_tokens INTEGER NOT NULL CHECK (output_tokens >= 0),
    latency_ms INTEGER NOT NULL CHECK (latency_ms >= 0),
    ok INTEGER NOT NULL CHECK (ok IN (0, 1)),
    created_at INTEGER NOT NULL
) STRICT;
INSERT INTO ai_usage_new SELECT * FROM ai_usage;
DROP TABLE ai_role_models;
DROP TABLE ai_usage;
DROP TABLE ai_providers;
ALTER TABLE ai_providers_new RENAME TO ai_providers;
ALTER TABLE ai_role_models_new RENAME TO ai_role_models;
ALTER TABLE ai_usage_new RENAME TO ai_usage;
CREATE INDEX idx_ai_role_models_provider ON ai_role_models (provider_id);
CREATE INDEX idx_ai_usage_provider_time ON ai_usage (provider_id, created_at);
CREATE INDEX idx_ai_usage_time ON ai_usage (created_at);
