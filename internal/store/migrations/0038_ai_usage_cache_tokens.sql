-- ai_usage counts, for each call, the input tokens read from and written to
-- the host's prompt cache (ADR 0026). They are part of input_tokens too; they
-- are kept apart because the host prices them apart. Calls recorded before
-- this, and calls to hosts that report no cache, read as 0.

-- +goose Up
ALTER TABLE ai_usage ADD COLUMN cache_read_tokens INTEGER NOT NULL DEFAULT 0 CHECK (cache_read_tokens >= 0);
ALTER TABLE ai_usage ADD COLUMN cache_write_tokens INTEGER NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0);

-- +goose Down
ALTER TABLE ai_usage DROP COLUMN cache_write_tokens;
ALTER TABLE ai_usage DROP COLUMN cache_read_tokens;
