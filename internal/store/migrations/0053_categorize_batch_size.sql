-- How many groups one auto-categorize run judges, at most, and so the most
-- collections it proposes. An admin picks it in Settings › Libraries; it
-- stays 25, the batch every run judged before, until one does. Each group
-- is still its own call, so a larger batch makes a run longer, never a
-- prompt bigger.

-- +goose Up
ALTER TABLE categorize_settings
    ADD COLUMN batch_size INTEGER NOT NULL DEFAULT 25 CHECK (batch_size BETWEEN 1 AND 100);

-- +goose Down
ALTER TABLE categorize_settings DROP COLUMN batch_size;
