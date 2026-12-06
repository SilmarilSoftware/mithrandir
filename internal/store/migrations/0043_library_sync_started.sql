-- When the sync that filled a library's mirror of Plex started. An output's
-- drift is judged against it, not against synced_at: a write Mithrandir made
-- after the sync read Plex is not in the mirror, even when the sync finished
-- later. Syncs and writes never overlapped before this migration, so existing
-- rows take the time their sync finished.

-- +goose Up
ALTER TABLE libraries ADD COLUMN sync_started_at INTEGER;
UPDATE libraries SET sync_started_at = synced_at;

-- +goose Down
ALTER TABLE libraries DROP COLUMN sync_started_at;
