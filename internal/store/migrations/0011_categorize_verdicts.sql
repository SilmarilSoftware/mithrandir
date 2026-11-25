-- Auto-categorization's memory: one row for each candidate group a
-- proposals.categorize job has judged, written with the group's work row and
-- kept when the run stages and the work rows are cleared. A later run
-- skips a group it finds here unless the group has an item that was not in
-- it when it was judged, so no group is paid for twice and a run can judge
-- the library a batch at a time.
--
-- item_ids is a JSON array of the items the group had when it was judged,
-- not the ones the model kept. A group judged again replaces its row.

-- +goose Up
CREATE TABLE categorize_verdicts (
    library_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    group_key TEXT NOT NULL CHECK (group_key <> ''),
    outcome TEXT NOT NULL CHECK (outcome IN ('kept', 'dropped', 'skipped')),
    item_ids TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(item_ids)),
    judged_at INTEGER NOT NULL,
    PRIMARY KEY (library_id, user_id, group_key),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;

-- +goose Down
DROP TABLE categorize_verdicts;
