-- AI usage: one row per model call, with the tokens it used and how long it
-- took, so an admin can see what each provider costs. A provider can also
-- carry a monthly token cap; zero means no cap. Usage goes with its provider
-- when the provider is deleted.

-- +goose Up
ALTER TABLE ai_providers ADD COLUMN monthly_token_cap INTEGER NOT NULL DEFAULT 0 CHECK (monthly_token_cap >= 0);

CREATE TABLE ai_usage (
    id INTEGER PRIMARY KEY,
    provider_id TEXT NOT NULL REFERENCES ai_providers (id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('chat', 'categorize', 'embed', 'test')),
    model TEXT NOT NULL CHECK (model <> ''),
    input_tokens INTEGER NOT NULL CHECK (input_tokens >= 0),
    output_tokens INTEGER NOT NULL CHECK (output_tokens >= 0),
    latency_ms INTEGER NOT NULL CHECK (latency_ms >= 0),
    ok INTEGER NOT NULL CHECK (ok IN (0, 1)),
    created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX idx_ai_usage_provider_time ON ai_usage (provider_id, created_at);
CREATE INDEX idx_ai_usage_time ON ai_usage (created_at);

-- +goose Down
DROP TABLE ai_usage;
ALTER TABLE ai_providers DROP COLUMN monthly_token_cap;
