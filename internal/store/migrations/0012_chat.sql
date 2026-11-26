-- Chat: library-scoped conversations, their messages and the proposal drafts
-- the model produced in them.
--
-- A message keeps the provider-neutral form of native tool calling: an
-- assistant message lists the tool calls it made, and a tool message lists
-- their results, each as a JSON array. position orders a conversation's
-- messages. A draft belongs to the message that produced it and holds the
-- draft_proposal output as JSON; proposal_id is set once it is staged.
-- Every row carries user_id, and children point at their parent through the
-- composite (id, user_id) key.

-- +goose Up
CREATE TABLE chat_conversations (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    library_id TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_chat_conversations_library ON chat_conversations (library_id, user_id, updated_at);
CREATE INDEX idx_chat_conversations_user ON chat_conversations (user_id);

CREATE TABLE chat_messages (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    conversation_id TEXT NOT NULL,
    position INTEGER NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'tool')),
    text TEXT NOT NULL DEFAULT '',
    tool_calls TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tool_calls) AND json_type(tool_calls) = 'array'),
    tool_results TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tool_results) AND json_type(tool_results) = 'array'),
    input_tokens INTEGER NOT NULL DEFAULT 0 CHECK (input_tokens >= 0),
    output_tokens INTEGER NOT NULL DEFAULT 0 CHECK (output_tokens >= 0),
    created_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    UNIQUE (id, conversation_id, user_id),
    UNIQUE (conversation_id, position),
    FOREIGN KEY (conversation_id, user_id) REFERENCES chat_conversations (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_chat_messages_user ON chat_messages (user_id);

-- proposal_id has no ON DELETE action: SET NULL would also null user_id.
CREATE TABLE chat_proposals (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    conversation_id TEXT NOT NULL,
    message_id TEXT NOT NULL,
    draft TEXT NOT NULL CHECK (json_valid(draft) AND json_type(draft) = 'object'),
    proposal_id TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (id, user_id),
    FOREIGN KEY (conversation_id, user_id) REFERENCES chat_conversations (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (message_id, conversation_id, user_id) REFERENCES chat_messages (id, conversation_id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (proposal_id, user_id) REFERENCES proposals (id, user_id)
) STRICT;
CREATE INDEX idx_chat_proposals_conversation ON chat_proposals (conversation_id);
CREATE INDEX idx_chat_proposals_message ON chat_proposals (message_id);
CREATE INDEX idx_chat_proposals_proposal ON chat_proposals (proposal_id);
CREATE INDEX idx_chat_proposals_user ON chat_proposals (user_id);

-- +goose Down
DROP TABLE chat_proposals;
DROP TABLE chat_messages;
DROP TABLE chat_conversations;
