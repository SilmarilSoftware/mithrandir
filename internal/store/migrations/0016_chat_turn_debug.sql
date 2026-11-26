-- Chat turn debug: what each chat turn sent to the model, for the admin's
-- prompt debug view. A turn is keyed by the user message it answers. rounds
-- is the turn's model calls as one JSON object, written by internal/chat.
-- Only the last few turns of each user are kept: saving a turn prunes the
-- user's older ones.

-- +goose Up
CREATE TABLE chat_turn_debug (
    message_id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL,
    conversation_id TEXT NOT NULL,
    debug TEXT NOT NULL CHECK (json_valid(debug) AND json_type(debug) = 'object'),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (message_id, conversation_id, user_id) REFERENCES chat_messages (id, conversation_id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_chat_turn_debug_user ON chat_turn_debug (user_id, created_at);
CREATE INDEX idx_chat_turn_debug_conversation ON chat_turn_debug (conversation_id);

-- +goose Down
DROP TABLE chat_turn_debug;
