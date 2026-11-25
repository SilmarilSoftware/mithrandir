-- Auto-categorization's work table: one row for each candidate group the
-- proposals.categorize job has judged, written as soon as the model's answer
-- is validated. A job that restarts, or a run that follows a failed one,
-- skips the groups that already have a row, and progress counts rows. When
-- the last group is judged, one transaction turns the kept rows into an
-- `auto` proposal run and deletes the library's rows.
--
-- position is the group's place in judging order, so proposals stage in
-- score order. reason is the model's reason for a kept or dropped group, and
-- why a skipped group was skipped. item_ids is a JSON array of the kept
-- items, in order.

-- +goose Up
CREATE TABLE categorize_results (
    job_id TEXT NOT NULL CHECK (job_id <> ''),
    group_key TEXT NOT NULL CHECK (group_key <> ''),
    user_id TEXT NOT NULL,
    library_id TEXT NOT NULL,
    position INTEGER NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('kept', 'dropped', 'skipped')),
    type TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    item_ids TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(item_ids)),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (job_id, group_key),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_categorize_results_library ON categorize_results (library_id, user_id);

-- +goose Down
DROP TABLE categorize_results;
