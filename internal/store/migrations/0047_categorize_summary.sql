-- Categorize status used to rebuild the candidate engine's input from the
-- whole library on every request (ADR 0033). Now each library counts the
-- changes to what that input reads (categorize_inputs), and a background job
-- saves a summary computed from one value of that count. Status reads the
-- summary, and knows it is stale when the count has moved on.
--
-- Triggers move the count, so no write path can forget to: a finished sync
-- (items and Plex collections only change in a sync), a proposal, its run or
-- its items, a remembered verdict, and a managed output.

-- +goose Up
ALTER TABLE libraries ADD COLUMN categorize_inputs INTEGER NOT NULL DEFAULT 0;

CREATE TABLE categorize_summaries (
    library_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    inputs INTEGER NOT NULL,
    unjudged INTEGER NOT NULL CHECK (unjudged >= 0),
    judged_before INTEGER NOT NULL CHECK (judged_before >= 0),
    next_groups TEXT NOT NULL,
    computed_at INTEGER NOT NULL,
    PRIMARY KEY (library_id, user_id),
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE
) STRICT;

-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_after_sync AFTER UPDATE OF synced_at ON libraries
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1 WHERE id = NEW.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_run_deleted AFTER DELETE ON proposal_runs
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1 WHERE id = OLD.library_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_proposal_inserted AFTER INSERT ON proposals
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1
    WHERE id = (SELECT library_id FROM proposal_runs WHERE id = NEW.run_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_proposal_updated AFTER UPDATE OF run_id, type, title, target, state, output_id ON proposals
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1
    WHERE id IN (SELECT library_id FROM proposal_runs WHERE id IN (OLD.run_id, NEW.run_id));
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_proposal_deleted AFTER DELETE ON proposals
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1
    WHERE id = (SELECT library_id FROM proposal_runs WHERE id = OLD.run_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_proposal_item_inserted AFTER INSERT ON proposal_items
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1
    WHERE id = (SELECT r.library_id FROM proposals p JOIN proposal_runs r ON r.id = p.run_id WHERE p.id = NEW.proposal_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_proposal_item_deleted AFTER DELETE ON proposal_items
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1
    WHERE id = (SELECT r.library_id FROM proposals p JOIN proposal_runs r ON r.id = p.run_id WHERE p.id = OLD.proposal_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_verdict_inserted AFTER INSERT ON categorize_verdicts
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1 WHERE id = NEW.library_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_verdict_updated AFTER UPDATE ON categorize_verdicts
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1 WHERE id IN (OLD.library_id, NEW.library_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_verdict_deleted AFTER DELETE ON categorize_verdicts
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1 WHERE id = OLD.library_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_output_inserted AFTER INSERT ON managed_outputs
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1 WHERE id = NEW.library_id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_output_updated AFTER UPDATE OF library_id, kind, rating_key, deleted_at ON managed_outputs
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1 WHERE id IN (OLD.library_id, NEW.library_id);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER categorize_inputs_output_deleted AFTER DELETE ON managed_outputs
BEGIN
    UPDATE libraries SET categorize_inputs = categorize_inputs + 1 WHERE id = OLD.library_id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER categorize_inputs_output_deleted;
DROP TRIGGER categorize_inputs_output_updated;
DROP TRIGGER categorize_inputs_output_inserted;
DROP TRIGGER categorize_inputs_verdict_deleted;
DROP TRIGGER categorize_inputs_verdict_updated;
DROP TRIGGER categorize_inputs_verdict_inserted;
DROP TRIGGER categorize_inputs_proposal_item_deleted;
DROP TRIGGER categorize_inputs_proposal_item_inserted;
DROP TRIGGER categorize_inputs_proposal_deleted;
DROP TRIGGER categorize_inputs_proposal_updated;
DROP TRIGGER categorize_inputs_proposal_inserted;
DROP TRIGGER categorize_inputs_run_deleted;
DROP TRIGGER categorize_inputs_after_sync;
DROP TABLE categorize_summaries;
ALTER TABLE libraries DROP COLUMN categorize_inputs;
