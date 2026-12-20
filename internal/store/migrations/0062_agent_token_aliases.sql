-- The short numbers (aliases) an agent token's MCP client names items by,
-- as a chat does, kept across its calls and restarts. Alias n is the n-th
-- item the token was shown: rows are only added, from 1 up without gaps,
-- and go with the token. item_id has no foreign key: an item a sync removes
-- keeps its number, which then names nothing, so no later item takes it.

-- +goose Up
CREATE TABLE agent_token_aliases (
    token_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    alias INTEGER NOT NULL CHECK (alias > 0),
    item_id TEXT NOT NULL CHECK (item_id <> ''),
    PRIMARY KEY (token_id, alias),
    UNIQUE (token_id, item_id),
    FOREIGN KEY (token_id, user_id) REFERENCES agent_tokens (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_agent_token_aliases_user ON agent_token_aliases (user_id);

-- +goose Down
DROP TABLE agent_token_aliases;
