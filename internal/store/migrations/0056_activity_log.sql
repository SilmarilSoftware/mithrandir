-- Activity: one row for each change Mithrandir made to a person's
-- collections and playlists, in Plex or in its own record of them, for the
-- Activity page. A row keeps the title and films as they were, so it still
-- reads right after the collection is renamed, emptied or deleted.
--
-- kind is one of the store.Activity* constants. automatic is 1 when
-- Mithrandir did it on its own (an auto-apply rule added a film, or turned
-- itself off for reason). added and removed count the films the change
-- added and removed; films holds the first of them by name, as
-- {"added": [{"title", "year"}], "removed": [...]}. auto_addition_id names
-- the output_auto_additions row an auto_added change made, so the page can
-- offer Undo. proposal_id is for changes a proposal made.
--
-- Rows hang off the library, so disconnecting its server deletes them, and
-- are pruned with usage history (instance_settings.usage_retention_days).

-- +goose Up
CREATE TABLE activity_log (
    id TEXT PRIMARY KEY CHECK (id <> ''),
    user_id TEXT NOT NULL,
    library_id TEXT NOT NULL,
    output_id TEXT,
    proposal_id TEXT,
    auto_addition_id TEXT,
    kind TEXT NOT NULL CHECK (kind <> ''),
    automatic INTEGER NOT NULL DEFAULT 0 CHECK (automatic IN (0, 1)),
    reason TEXT NOT NULL DEFAULT '',
    target TEXT NOT NULL CHECK (target IN ('collection', 'playlist')),
    title TEXT NOT NULL,
    added INTEGER NOT NULL DEFAULT 0 CHECK (added >= 0),
    removed INTEGER NOT NULL DEFAULT 0 CHECK (removed >= 0),
    films TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(films) AND json_type(films) = 'object'),
    created_at INTEGER NOT NULL,
    FOREIGN KEY (library_id, user_id) REFERENCES libraries (id, user_id) ON DELETE CASCADE,
    FOREIGN KEY (output_id, user_id) REFERENCES managed_outputs (id, user_id) ON DELETE CASCADE
) STRICT;
CREATE INDEX idx_activity_log_user ON activity_log (user_id, created_at, id);
CREATE INDEX idx_activity_log_library ON activity_log (library_id);
CREATE INDEX idx_activity_log_output ON activity_log (output_id);

-- The films a Sync to Plex is putting back or taking out, kept until it
-- finishes, so a retry after a partial or unrecorded write still records
-- what the earlier attempts wrote.
ALTER TABLE managed_outputs ADD COLUMN resync_films TEXT NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE managed_outputs DROP COLUMN resync_films;
DROP TABLE activity_log;
