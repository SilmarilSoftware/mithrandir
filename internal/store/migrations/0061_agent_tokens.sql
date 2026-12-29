-- Agent tokens let an MCP client, such as Claude Code, act as one person
-- through Mithrandir's MCP server. The person makes one in Settings, names
-- it after where it is used and sees it once; only its SHA-256 hash is
-- stored. A token acts with its user's own access: it joins tenant_users, so
-- it stops working when the user is disabled, and goes with the user.
-- Revoking a token deletes its row. last_used_at is null until first use.

-- +goose Up
CREATE TABLE agent_tokens (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (name <> ''),
    token_hash BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    last_used_at INTEGER,
    created_at INTEGER NOT NULL,
    UNIQUE (id, user_id)
) STRICT;
CREATE INDEX idx_agent_tokens_user ON agent_tokens (user_id, created_at);

-- +goose Down
DROP TABLE agent_tokens;
