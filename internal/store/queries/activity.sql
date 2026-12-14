-- Activity: what Mithrandir changed in a person's collections and
-- playlists. Like every tenant query they join tenant_users and filter by
-- @user_id.

-- name: InsertActivity :execrows
-- Records a change to one of the user's outputs, with its library, kind and
-- title as they are now.
INSERT INTO activity_log (
    id, user_id, library_id, output_id, auto_addition_id, kind, automatic, reason,
    target, title, added, removed, films, created_at
)
SELECT @id, m.user_id, m.library_id, m.id, @auto_addition_id, @kind, @automatic, @reason,
    m.kind, m.title, @added, @removed, @films, @now
FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
WHERE m.id = @output_id AND m.user_id = @user_id;

-- name: ListActivity :many
-- The user's changes from before (@before_at, @before_id), newest first,
-- in @libraries, and collection changes only in @collection_libraries
-- (both JSON arrays: sqlc.slice breaks the numbered parameters after it).
-- live_output_id is the output while Mithrandir
-- still manages it; undone and undoable say what became of an auto
-- addition.
SELECT a.id, a.library_id, a.kind, a.automatic, a.reason, a.target, a.title,
    a.added, a.removed, a.films, a.created_at,
    CAST(COALESCE(m.id, '') AS TEXT) AS live_output_id,
    CAST(COALESCE(a.auto_addition_id, '') AS TEXT) AS auto_addition_id,
    CAST(x.undone_at IS NOT NULL AS INTEGER) AS undone,
    CAST(x.id IS NOT NULL AND x.undone_at IS NULL AND m.id IS NOT NULL AS INTEGER) AS undoable
FROM activity_log a
JOIN tenant_users t ON t.id = a.user_id
LEFT JOIN managed_outputs m ON m.id = a.output_id AND m.user_id = a.user_id AND m.deleted_at IS NULL
LEFT JOIN output_auto_additions x ON x.id = a.auto_addition_id AND x.user_id = a.user_id
WHERE a.user_id = @user_id
    AND a.library_id IN (SELECT value FROM json_each(@libraries))
    AND (a.target <> 'collection' OR a.library_id IN (SELECT value FROM json_each(@collection_libraries)))
    AND (a.created_at < @before_at OR (a.created_at = @before_at AND a.id < @before_id))
ORDER BY a.created_at DESC, a.id DESC
LIMIT @lim;

-- name: PruneActivity :execrows
-- Walks each person's changes through their index.
DELETE FROM activity_log WHERE activity_log.user_id IN (SELECT id FROM users) AND activity_log.created_at < @before;

-- name: GetManagedOutputResyncFilms :one
-- The films a Sync to Plex of one of the user's outputs has written or is
-- writing, not yet recorded as activity.
SELECT m.resync_films FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
WHERE m.id = @id AND m.user_id = @user_id;

-- name: SetManagedOutputResyncFilms :execrows
UPDATE managed_outputs SET resync_films = @films
WHERE managed_outputs.id = @id AND managed_outputs.user_id = @user_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = managed_outputs.user_id);
