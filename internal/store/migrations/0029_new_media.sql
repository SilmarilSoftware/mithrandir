-- New media: after a sync adds films, the outputs.new_media job asks the
-- categorize model which of the library's managed collections each new
-- film belongs in.
--
-- proposals.output_id names the managed output an "add to collection"
-- proposal adds its films to; it is NULL for a proposal that creates a new
-- collection or playlist. The tenancy scope is the proposal's user_id, as
-- for every proposal query; it has no foreign key so the column can be
-- dropped again.
--
-- output_auto_additions records each film a collection's auto-apply rule
-- added (ADR 0020): which output, which film, on whose behalf (set_by, who
-- turned the rule on) and when. undone_at is set when the user undoes it.

-- +goose Up
ALTER TABLE proposals ADD COLUMN output_id TEXT CHECK (output_id <> '');

CREATE TABLE output_auto_additions (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    output_id TEXT NOT NULL,
    item_id TEXT NOT NULL,
    set_by TEXT,
    created_at INTEGER NOT NULL,
    undone_at INTEGER,
    UNIQUE (id, user_id),
    FOREIGN KEY (output_id, user_id) REFERENCES managed_outputs (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_output_auto_additions_user ON output_auto_additions (user_id, created_at);
CREATE INDEX idx_output_auto_additions_output ON output_auto_additions (output_id);
CREATE INDEX idx_output_auto_additions_item ON output_auto_additions (item_id);

-- +goose Down
DROP TABLE output_auto_additions;
ALTER TABLE proposals DROP COLUMN output_id;
