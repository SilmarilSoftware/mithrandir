-- A rejected proposal can be deleted (issue #397). A chat draft that was
-- staged as that proposal is kept: its proposal_id is cleared, since the
-- foreign key cannot point at a deleted row, and proposal_deleted_at says
-- when its proposal went, so the conversation can show it was deleted. A
-- draft staged again gets a new proposal and the column is cleared.

-- +goose Up
ALTER TABLE chat_proposals ADD COLUMN proposal_deleted_at INTEGER;

-- +goose Down
ALTER TABLE chat_proposals DROP COLUMN proposal_deleted_at;
