-- Chat item aliases: the item IDs a conversation's tool results named, in the
-- order their aliases were handed out (alias n is element n-1), so an alias
-- keeps meaning the same item for the whole conversation.

-- +goose Up
ALTER TABLE chat_conversations ADD COLUMN item_aliases TEXT NOT NULL DEFAULT '[]'
    CHECK (json_valid(item_aliases) AND json_type(item_aliases) = 'array');

-- +goose Down
ALTER TABLE chat_conversations DROP COLUMN item_aliases;
