-- People pick which offered chat model answers them.
--
-- chat_model_picks: each person's last pick, which their next message uses.
--   It goes when the model stops being offered, and the person is back on
--   the default (the chat role).
-- chat_messages.chat_provider_id, .chat_model and .chat_model_name: on a
--   person's message, the offered model they sent it to, and its name then.
--   The turn answers with that model while it is still offered, and the chat
--   page marks where a conversation switched models by the names. Empty on
--   older messages and on the model's own.

-- +goose Up
CREATE TABLE chat_model_picks (
    user_id TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    chat_model_id INTEGER NOT NULL REFERENCES chat_models (id) ON DELETE CASCADE,
    updated_at INTEGER NOT NULL
) STRICT;
CREATE INDEX idx_chat_model_picks_model ON chat_model_picks (chat_model_id);

ALTER TABLE chat_messages ADD COLUMN chat_provider_id TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_messages ADD COLUMN chat_model TEXT NOT NULL DEFAULT '';
ALTER TABLE chat_messages ADD COLUMN chat_model_name TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE chat_messages DROP COLUMN chat_model_name;
ALTER TABLE chat_messages DROP COLUMN chat_model;
ALTER TABLE chat_messages DROP COLUMN chat_provider_id;
DROP TABLE chat_model_picks;
