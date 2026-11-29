-- chat_conversations.seed_item_id is the library item a conversation was
-- started from ("Chat about this film"), or NULL for a plain chat. The item
-- is checked to be one of the user's live items in the conversation's
-- library when the conversation is created. It has no foreign key: an item
-- that is later removed leaves the conversation without a seed, which reads
-- treat as no seed.

-- +goose Up
ALTER TABLE chat_conversations ADD COLUMN seed_item_id TEXT CHECK (seed_item_id <> '');

-- +goose Down
ALTER TABLE chat_conversations DROP COLUMN seed_item_id;
