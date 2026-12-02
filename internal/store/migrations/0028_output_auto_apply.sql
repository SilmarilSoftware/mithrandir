-- A managed collection's auto-apply rule: when it is on, Mithrandir may add
-- single new films that fit to that collection without a proposal. An admin
-- who can write the collection turns it on, which is the explicit action
-- Non-negotiable 1 asks for (ADR 0020); playlists never have one.
-- auto_apply_set_by and auto_apply_set_at say who turned it on and when.
-- The rule turns itself off when the output is deleted, when a sync finds it
-- drifted or missing in Plex, or when its user loses write access to the
-- server; auto_apply_off_reason and auto_apply_off_at say why and when.

-- +goose Up
ALTER TABLE managed_outputs ADD COLUMN auto_apply INTEGER NOT NULL DEFAULT 0
    CHECK (auto_apply IN (0, 1) AND (auto_apply = 0 OR kind = 'collection'));
ALTER TABLE managed_outputs ADD COLUMN auto_apply_set_by TEXT;
ALTER TABLE managed_outputs ADD COLUMN auto_apply_set_at INTEGER;
ALTER TABLE managed_outputs ADD COLUMN auto_apply_off_reason TEXT
    CHECK (auto_apply_off_reason IN ('deleted', 'drifted', 'missing', 'lost_access'));
ALTER TABLE managed_outputs ADD COLUMN auto_apply_off_at INTEGER;

-- +goose Down
ALTER TABLE managed_outputs DROP COLUMN auto_apply_off_at;
ALTER TABLE managed_outputs DROP COLUMN auto_apply_off_reason;
ALTER TABLE managed_outputs DROP COLUMN auto_apply_set_at;
ALTER TABLE managed_outputs DROP COLUMN auto_apply_set_by;
ALTER TABLE managed_outputs DROP COLUMN auto_apply;
