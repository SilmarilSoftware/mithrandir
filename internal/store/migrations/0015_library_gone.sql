-- Gone libraries: a sync that no longer sees one of its connection's
-- sections sets gone_at on that library. A gone library keeps its items and
-- proposals but is hidden everywhere; its next finished sync clears the mark.

-- +goose Up
ALTER TABLE libraries ADD COLUMN gone_at INTEGER;

-- +goose Down
ALTER TABLE libraries DROP COLUMN gone_at;
