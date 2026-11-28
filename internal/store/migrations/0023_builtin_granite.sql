-- The builtin provider's model changed from all-minilm-l6-v2 to
-- granite-embedding-small-english-r2 (docs/adr/0015). A role still naming the
-- old model would fail to embed, so it moves to the new one; the new name
-- changes the index fingerprint, so the library is embedded again.

-- +goose Up
UPDATE ai_role_models SET model = 'granite-embedding-small-english-r2'
WHERE model = 'all-minilm-l6-v2'
  AND provider_id IN (SELECT id FROM ai_providers WHERE type = 'builtin');

-- +goose Down
UPDATE ai_role_models SET model = 'all-minilm-l6-v2'
WHERE model = 'granite-embedding-small-english-r2'
  AND provider_id IN (SELECT id FROM ai_providers WHERE type = 'builtin');
