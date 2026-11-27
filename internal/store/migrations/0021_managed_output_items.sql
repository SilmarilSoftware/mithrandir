-- managed_output_items records which films Mithrandir last wrote to each
-- managed output, in order. Until now that was the output's last proposal's
-- items; once an output's films are edited the two differ, so the record
-- moves here, filled from each output's last proposal.
--
-- managed_output_edits holds the films an edit asks for while its
-- output.update job is queued or running. The job writes the difference to
-- Plex and only then makes them the output's recorded items, so a failed
-- update leaves the record as it was.

-- +goose Up
CREATE TABLE managed_output_items (
    output_id TEXT NOT NULL,
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    position INTEGER NOT NULL,
    PRIMARY KEY (output_id, item_id),
    FOREIGN KEY (output_id, user_id) REFERENCES managed_outputs (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_managed_output_items_item ON managed_output_items (item_id);

CREATE TABLE managed_output_edits (
    output_id TEXT NOT NULL,
    item_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    position INTEGER NOT NULL,
    PRIMARY KEY (output_id, item_id),
    FOREIGN KEY (output_id, user_id) REFERENCES managed_outputs (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (item_id, user_id) REFERENCES library_items (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_managed_output_edits_item ON managed_output_edits (item_id);

INSERT INTO managed_output_items (output_id, item_id, user_id, position)
SELECT m.id, pi.item_id, m.user_id, pi.position
FROM managed_outputs m
JOIN proposal_items pi ON pi.proposal_id = m.last_proposal_id AND pi.user_id = m.user_id;

-- +goose Down
DROP TABLE managed_output_edits;
DROP TABLE managed_output_items;
