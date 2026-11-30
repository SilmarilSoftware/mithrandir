-- chat_conversations.seed_output_id is the managed collection or playlist a
-- conversation was started from ("Chat about it" on a collection), or NULL.
-- It is checked to be one of the user's live managed outputs in the
-- conversation's library when the conversation is created. Like
-- seed_item_id it has no foreign key: an output deleted later leaves the
-- conversation without a seed, which reads treat as no seed.

-- +goose Up
ALTER TABLE chat_conversations ADD COLUMN seed_output_id TEXT CHECK (seed_output_id <> '');

-- +goose Down
ALTER TABLE chat_conversations DROP COLUMN seed_output_id;
