-- Chat debug snapshots. An admin turns Debug on for themselves in Settings ›
-- Debug; their chat turns then show a Debug button, which saves a copy of
-- what the conversation's turns sent to the model so far. A snapshot is a
-- self-contained copy, kept until its owner deletes it: deleting the chat
-- or the turn debugs it was built from does not delete it. It never holds a
-- provider key or a Plex token, only prompts, titles and tool results.

-- +goose Up
CREATE TABLE chat_debug_settings (
    user_id TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE chat_debug_snapshots (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    conversation_id TEXT NOT NULL,
    message_id TEXT NOT NULL,
    title TEXT NOT NULL,
    turns INTEGER NOT NULL CHECK (turns > 0),
    snapshot TEXT NOT NULL CHECK (json_valid(snapshot) AND json_type(snapshot) = 'object'),
    created_at INTEGER NOT NULL
) STRICT;
CREATE INDEX idx_chat_debug_snapshots_user ON chat_debug_snapshots (user_id, created_at);

-- +goose Down
DROP TABLE chat_debug_snapshots;
DROP TABLE chat_debug_settings;
