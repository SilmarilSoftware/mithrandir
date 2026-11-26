-- Library selection: an admin picks the libraries Mithrandir organises.
-- Sync, indexing and auto-categorize skip a library that is not enabled. A
-- library that already has films when this ships stays enabled, so existing
-- installs keep working; the sync decides the flag of a library it finds
-- later.

-- +goose Up
ALTER TABLE libraries ADD COLUMN enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1));
UPDATE libraries SET enabled = 1
WHERE EXISTS (
    SELECT 1 FROM library_items i
    WHERE i.library_id = libraries.id AND i.user_id = libraries.user_id AND i.deleted_at IS NULL
);

-- +goose Down
ALTER TABLE libraries DROP COLUMN enabled;
