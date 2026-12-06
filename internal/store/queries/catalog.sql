-- Catalog queries. Every query joins tenant_users and filters by @user_id;
-- child rows reach their parent through the composite (id, user_id) keys.

-- name: UpsertLibrary :execrows
-- @enabled applies to a new library only; an existing one keeps its flag.
INSERT INTO libraries (id, user_id, connection_id, section_key, title, media_type, enabled, created_at, updated_at)
SELECT @id, c.user_id, c.id, @section_key, @title, @media_type, @enabled, @now, @now
FROM plex_connections c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.id = @connection_id AND c.user_id = @user_id
ON CONFLICT (connection_id, section_key) DO UPDATE SET
    title = excluded.title,
    media_type = excluded.media_type,
    updated_at = excluded.updated_at;

-- name: GetLibraryBySection :one
SELECT l.*
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.connection_id = @connection_id AND l.section_key = @section_key AND l.user_id = @user_id;

-- name: ListLibraries :many
-- Gone libraries are left out.
SELECT l.*
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.user_id = @user_id AND l.gone_at IS NULL
ORDER BY l.title, l.id;

-- name: ConnectionHasLibraries :one
-- Whether any sync of the connection has recorded a library, gone or not.
SELECT EXISTS (
    SELECT 1 FROM libraries l
    JOIN tenant_users t ON t.id = l.user_id
    WHERE l.connection_id = @connection_id AND l.user_id = @user_id
) AS has_libraries;

-- name: AdminSetLibraryEnabled :execrows
-- Turns one of the acting admin's own libraries on or off. A gone library,
-- another user's library, or a user who is not an active admin changes
-- nothing.
UPDATE libraries SET enabled = @enabled, updated_at = @now
WHERE libraries.id = @id AND libraries.user_id = @admin_id AND libraries.gone_at IS NULL
    AND EXISTS (SELECT 1 FROM tenant_users a WHERE a.id = @admin_id AND a.role = 'admin');

-- name: ListConnectionSectionKeys :many
-- The section keys of a connection's libraries that are not gone yet.
SELECT l.section_key
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.connection_id = @connection_id AND l.user_id = @user_id AND l.gone_at IS NULL
ORDER BY l.section_key;

-- name: MarkLibraryGone :execrows
UPDATE libraries SET gone_at = @now, updated_at = @now
WHERE libraries.connection_id = @connection_id AND libraries.section_key = @section_key
    AND libraries.user_id = @user_id AND libraries.gone_at IS NULL
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = libraries.user_id);

-- name: ClearLibraryGone :execrows
-- A finished sync that saw the section of a library that is off clears its
-- gone mark, since there is nothing to read.
UPDATE libraries SET gone_at = NULL, updated_at = @now
WHERE libraries.id = @library_id AND libraries.user_id = @user_id AND libraries.gone_at IS NOT NULL
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = libraries.user_id);

-- name: MarkLibrarySynced :execrows
-- A finished sync also clears the gone mark of a section that came back.
UPDATE libraries SET synced_at = @now, sync_started_at = @started, gone_at = NULL, updated_at = @now
WHERE libraries.id = @library_id AND libraries.user_id = @user_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = libraries.user_id);

-- name: UpsertLibraryItem :one
INSERT INTO library_items (id, user_id, library_id, rating_key, media_type, plex_guid, title, search_title, year, summary, thumb, duration_ms, details_hash, last_sync_id, first_sync_id, created_at, updated_at)
SELECT @id, l.user_id, l.id, @rating_key, @media_type, @plex_guid, @title, CAST(@search_title AS TEXT), @year, @summary, @thumb, @duration_ms, @details_hash, @sync_id, @sync_id, @now, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id
ON CONFLICT (library_id, rating_key) DO UPDATE SET
    media_type = excluded.media_type,
    plex_guid = excluded.plex_guid,
    title = excluded.title,
    search_title = excluded.search_title,
    year = excluded.year,
    summary = excluded.summary,
    thumb = excluded.thumb,
    duration_ms = excluded.duration_ms,
    details_hash = excluded.details_hash,
    last_sync_id = excluded.last_sync_id,
    deleted_at = NULL,
    updated_at = excluded.updated_at
RETURNING id;

-- name: ListItemSyncStates :many
-- The stored items of a page a sync read, by rating key, with the hash of
-- the details last written for each.
SELECT id, rating_key, details_hash, CAST(deleted_at IS NOT NULL AS INTEGER) AS deleted
FROM library_items
WHERE library_id = @library_id AND +user_id = @user_id AND rating_key IN (sqlc.slice(rating_keys));

-- name: MarkItemsSeen :exec
-- Marks live items whose details did not change as seen by the sync.
UPDATE library_items SET last_sync_id = @sync_id
WHERE +user_id = @user_id AND id IN (sqlc.slice(ids));

-- name: ListItemIDsFirstSynced :many
-- The library's live items that the sync first saved, by title.
SELECT id FROM library_items
WHERE library_id = @library_id AND user_id = @user_id AND first_sync_id = @sync_id AND deleted_at IS NULL
ORDER BY title, id;

-- name: ListItemsWithoutSearchTitle :many
-- Library items of every user with no search title yet. Store.Migrate fills
-- them; this is the only query that crosses tenants, and only for that.
SELECT id, title FROM library_items WHERE search_title IS NULL;

-- name: SetItemSearchTitle :exec
UPDATE library_items SET search_title = CAST(@search_title AS TEXT) WHERE id = @id;

-- name: DeleteItemsFacets :exec
-- Clears the facets of the items a sync is about to rewrite.
DELETE FROM library_item_facets WHERE +user_id = @user_id AND item_id IN (sqlc.slice(item_ids));

-- name: DeleteItemsGUIDs :exec
DELETE FROM library_item_guids WHERE +user_id = @user_id AND item_id IN (sqlc.slice(item_ids));

-- name: InsertItemFacets :exec
-- Writes many facets at once from a JSON array of [item_id, kind, value,
-- position]. The foreign key keeps each on an item of the user.
INSERT INTO library_item_facets (item_id, user_id, kind, value, position)
SELECT json_extract(j.value, '$[0]'), @user_id, json_extract(j.value, '$[1]'), json_extract(j.value, '$[2]'), json_extract(j.value, '$[3]')
FROM json_each(CAST(@rows AS TEXT)) j
WHERE true
ON CONFLICT DO NOTHING;

-- name: InsertItemGUIDs :exec
-- Writes many GUIDs at once from a JSON array of [item_id, guid].
INSERT INTO library_item_guids (item_id, user_id, guid)
SELECT json_extract(j.value, '$[0]'), @user_id, json_extract(j.value, '$[1]')
FROM json_each(CAST(@rows AS TEXT)) j
WHERE true
ON CONFLICT DO NOTHING;

-- name: SoftDeleteUnseenItems :execrows
UPDATE library_items SET deleted_at = @now, updated_at = @now
WHERE library_id = @library_id AND +user_id = @user_id AND last_sync_id <> @sync_id AND deleted_at IS NULL;

-- name: ListLibraryItemsAfter :many
-- One chunk of a library's items, soft-deleted ones included, by ID after
-- @after. The unary + keeps SQLite on the primary key, so each chunk
-- starts where the last ended instead of sorting the library again.
SELECT i.*
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE +i.library_id = @library_id AND +i.user_id = @user_id AND i.id > @after
ORDER BY i.id
LIMIT @chunk;

-- name: ListLibraryItemsByID :many
-- The unary + keeps SQLite on the primary key: with many IDs it would
-- otherwise scan the whole library by its title index.
SELECT i.*
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE +i.library_id = @library_id AND +i.user_id = @user_id AND i.id IN (sqlc.slice(ids))
ORDER BY i.title, i.id;

-- name: ListItemsFacets :many
SELECT item_id, kind, value
FROM library_item_facets
WHERE +user_id = @user_id AND item_id IN (sqlc.slice(item_ids))
ORDER BY item_id, kind, position;

-- name: ListItemsGUIDs :many
SELECT item_id, guid
FROM library_item_guids
WHERE +user_id = @user_id AND item_id IN (sqlc.slice(item_ids))
ORDER BY item_id, guid;

-- name: UpsertPlexCollection :one
INSERT INTO plex_collections (id, user_id, library_id, rating_key, title, subtype, smart, last_sync_id, created_at, updated_at)
SELECT @id, l.user_id, l.id, @rating_key, @title, @subtype, @smart, @sync_id, @now, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id
ON CONFLICT (library_id, rating_key) DO UPDATE SET
    title = excluded.title,
    subtype = excluded.subtype,
    smart = excluded.smart,
    last_sync_id = excluded.last_sync_id,
    updated_at = excluded.updated_at
RETURNING id;

-- name: DeleteCollectionItems :exec
DELETE FROM plex_collection_items WHERE collection_id = @collection_id AND user_id = @user_id;

-- name: InsertCollectionItem :exec
-- Members the catalog does not hold as a live item are skipped.
INSERT INTO plex_collection_items (collection_id, item_id, user_id, position)
SELECT @collection_id, i.id, i.user_id, @position
FROM library_items i
WHERE i.library_id = @library_id AND i.rating_key = @rating_key AND i.user_id = @user_id AND i.deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- name: DeleteUnseenCollections :execrows
DELETE FROM plex_collections
WHERE library_id = @library_id AND user_id = @user_id AND last_sync_id <> @sync_id;

-- name: ListPlexCollections :many
SELECT c.*
FROM plex_collections c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.library_id = @library_id AND c.user_id = @user_id
ORDER BY c.title, c.id;

-- name: ListLibraryCollectionMembers :many
SELECT m.collection_id, i.rating_key
FROM plex_collection_items m
JOIN library_items i ON i.id = m.item_id AND i.user_id = m.user_id
WHERE i.library_id = @library_id AND m.user_id = @user_id
ORDER BY m.collection_id, m.position;

-- name: ListLibrarySummaries :many
SELECT l.*,
    (SELECT count(*) FROM library_items i
     WHERE i.library_id = l.id AND i.user_id = l.user_id AND i.deleted_at IS NULL) AS item_count
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.user_id = @user_id AND l.gone_at IS NULL
ORDER BY l.title, l.id;

-- name: GetLibrary :one
-- A gone library is not found.
SELECT l.*
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @id AND l.user_id = @user_id AND l.gone_at IS NULL;

-- name: CountLiveLibraryItems :one
-- How many items SearchLiveLibraryItems matches in all.
SELECT count(*)
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.library_id = @library_id AND i.user_id = @user_id AND i.deleted_at IS NULL
    AND (CAST(@query AS TEXT) = '' OR instr(i.search_title, @query) > 0)
    AND (CAST(@decade AS INTEGER) = 0 OR (i.year >= @decade AND i.year < @decade + 10))
    AND (CAST(@genre AS TEXT) = '' OR EXISTS (SELECT 1 FROM library_item_facets f
        WHERE f.item_id = i.id AND f.user_id = i.user_id AND f.kind = 'genre' AND lower(f.value) = lower(@genre)))
    AND (CAST(@collection AS TEXT) = ''
        OR (@collection = 'in') = EXISTS (SELECT 1 FROM plex_collection_items m
            WHERE m.item_id = i.id AND m.user_id = i.user_id));

-- name: SearchLiveLibraryItems :many
-- Live items whose search_title contains @query, itself a search key
-- (store.searchKey), titles that start with it first, then by title. An
-- empty query matches every item. A non-zero @decade keeps the ten years
-- from it, @genre a genre ignoring ASCII case, and @collection 'in' or
-- 'none' the items in a Plex collection or in none.
SELECT sqlc.embed(i), CAST(coalesce(instr(i.search_title, @query) = 1, 0) AS INTEGER) AS prefix
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.library_id = @library_id AND i.user_id = @user_id AND i.deleted_at IS NULL
    AND (CAST(@query AS TEXT) = '' OR instr(i.search_title, @query) > 0)
    AND (CAST(@decade AS INTEGER) = 0 OR (i.year >= @decade AND i.year < @decade + 10))
    AND (CAST(@genre AS TEXT) = '' OR EXISTS (SELECT 1 FROM library_item_facets f
        WHERE f.item_id = i.id AND f.user_id = i.user_id AND f.kind = 'genre' AND lower(f.value) = lower(@genre)))
    AND (CAST(@collection AS TEXT) = ''
        OR (@collection = 'in') = EXISTS (SELECT 1 FROM plex_collection_items m
            WHERE m.item_id = i.id AND m.user_id = i.user_id))
ORDER BY prefix DESC, i.title, i.id
LIMIT @lim OFFSET @off;

-- name: ListItemsFacetValues :many
-- One facet kind's values for each of @ids, in order. The unary + keeps
-- SQLite from finding them through the user-wide value index, which on a
-- one-user instance scans every facet of the kind (migration 0042).
SELECT f.item_id, f.value
FROM library_item_facets f
JOIN tenant_users t ON t.id = f.user_id
WHERE +f.user_id = @user_id AND f.kind = @kind AND f.item_id IN (sqlc.slice('ids'))
ORDER BY f.item_id, f.position;

-- name: ListItemsInStagedProposals :many
-- Those of @ids that are in a proposal waiting for review.
SELECT DISTINCT pi.item_id
FROM proposal_items pi
JOIN proposals p ON p.id = pi.proposal_id AND p.user_id = pi.user_id
JOIN tenant_users t ON t.id = pi.user_id
WHERE pi.user_id = @user_id AND p.state = 'staged' AND pi.item_id IN (sqlc.slice('ids'));

-- name: ListLibraryDecades :many
-- The decades of a library's live items with a known year.
SELECT DISTINCT CAST(i.year / 10 * 10 AS INTEGER) AS decade
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.library_id = @library_id AND i.user_id = @user_id AND i.deleted_at IS NULL AND i.year > 0
ORDER BY decade;

-- name: ListLibraryGenres :many
-- The genres of a library's live items, the most common first.
SELECT f.value
FROM library_item_facets f
JOIN library_items i ON i.id = f.item_id AND i.user_id = f.user_id
JOIN tenant_users t ON t.id = f.user_id
WHERE i.library_id = @library_id AND f.user_id = @user_id AND i.deleted_at IS NULL AND f.kind = 'genre'
GROUP BY f.value
ORDER BY count(*) DESC, f.value;

-- name: GetLiveLibraryItem :one
SELECT i.*
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.id = @id AND i.library_id = @library_id AND i.user_id = @user_id AND i.deleted_at IS NULL;

-- name: ListItemFacets :many
-- The unary + keeps SQLite off the user-wide value index, which would read
-- every facet of the user to find one item's (migration 0042).
SELECT kind, value FROM library_item_facets
WHERE item_id = @item_id AND +user_id = @user_id
ORDER BY kind, position;

-- name: ListItemGUIDs :many
-- The unary + keeps SQLite off the user-wide GUID index (migration 0042).
SELECT guid FROM library_item_guids
WHERE item_id = @item_id AND +user_id = @user_id
ORDER BY guid;

-- name: ListItemCollectionTitles :many
SELECT c.title
FROM plex_collection_items m
JOIN plex_collections c ON c.id = m.collection_id AND c.user_id = m.user_id
WHERE m.item_id = @item_id AND m.user_id = @user_id
ORDER BY c.title, c.id;

-- name: FilterLiveLibraryItemIDs :many
-- The IDs of a library's live items that match every filter that is set,
-- by year, then title. A text filter matches a facet value or a Plex
-- collection title exactly, ignoring ASCII case; a zero year bound is unset.
-- A runtime bound is in minutes and compares the runtime rounded to the
-- minute; a zero bound is unset, and an item with no runtime never matches
-- a set one.
SELECT i.id
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.library_id = @library_id AND i.user_id = @user_id AND i.deleted_at IS NULL
    AND (CAST(@year AS INTEGER) = 0 OR i.year = @year)
    AND (CAST(@year_from AS INTEGER) = 0 OR i.year >= @year_from)
    AND (CAST(@year_to AS INTEGER) = 0 OR i.year <= @year_to)
    AND (CAST(@min_minutes AS INTEGER) = 0 OR (i.duration_ms > 0 AND (i.duration_ms + 30000) / 60000 >= @min_minutes))
    AND (CAST(@max_minutes AS INTEGER) = 0 OR (i.duration_ms > 0 AND (i.duration_ms + 30000) / 60000 <= @max_minutes))
    AND (CAST(@actor AS TEXT) = '' OR EXISTS (SELECT 1 FROM library_item_facets f
        WHERE f.item_id = i.id AND f.user_id = i.user_id AND f.kind = 'actor' AND lower(f.value) = lower(@actor)))
    AND (CAST(@director AS TEXT) = '' OR EXISTS (SELECT 1 FROM library_item_facets f
        WHERE f.item_id = i.id AND f.user_id = i.user_id AND f.kind = 'director' AND lower(f.value) = lower(@director)))
    AND (CAST(@genre AS TEXT) = '' OR EXISTS (SELECT 1 FROM library_item_facets f
        WHERE f.item_id = i.id AND f.user_id = i.user_id AND f.kind = 'genre' AND lower(f.value) = lower(@genre)))
    AND (CAST(@studio AS TEXT) = '' OR EXISTS (SELECT 1 FROM library_item_facets f
        WHERE f.item_id = i.id AND f.user_id = i.user_id AND f.kind = 'studio' AND lower(f.value) = lower(@studio)))
    AND (CAST(@label AS TEXT) = '' OR EXISTS (SELECT 1 FROM library_item_facets f
        WHERE f.item_id = i.id AND f.user_id = i.user_id AND f.kind = 'label' AND lower(f.value) = lower(@label)))
    AND (CAST(@collection AS TEXT) = '' OR EXISTS (SELECT 1 FROM plex_collection_items m
        JOIN plex_collections c ON c.id = m.collection_id AND c.user_id = m.user_id
        WHERE m.item_id = i.id AND m.user_id = i.user_id AND lower(c.title) = lower(@collection)))
ORDER BY i.year, i.title, i.id;

-- name: GetItemPosterSource :one
-- A live item of a library that is not gone, with its library's connection.
SELECT i.id, i.thumb, l.id AS library_id, l.connection_id
FROM library_items i
JOIN libraries l ON l.id = i.library_id AND l.user_id = i.user_id
JOIN tenant_users t ON t.id = i.user_id
WHERE i.id = @id AND i.user_id = @user_id AND i.deleted_at IS NULL AND l.gone_at IS NULL;

-- name: ListLiveItemSummaries :many
-- The live items of a library among @ids, in no particular order.
SELECT i.id, i.title, i.year
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.library_id = @library_id AND i.user_id = @user_id AND i.deleted_at IS NULL
    AND i.id IN (sqlc.slice('ids'));

-- name: UpsertPlexPlaylist :one
INSERT INTO plex_playlists (id, user_id, library_id, rating_key, title, last_sync_id, created_at, updated_at)
SELECT @id, l.user_id, l.id, @rating_key, @title, @sync_id, @now, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id
ON CONFLICT (library_id, rating_key) DO UPDATE SET
    title = excluded.title,
    last_sync_id = excluded.last_sync_id,
    updated_at = excluded.updated_at
RETURNING id;

-- name: TouchPlexPlaylist :one
-- Records that a sync saw a playlist the library already holds.
UPDATE plex_playlists
SET title = @title, last_sync_id = @sync_id, updated_at = @now
WHERE library_id = @library_id AND rating_key = @rating_key AND user_id = @user_id
RETURNING id;

-- name: DeletePlexPlaylist :exec
DELETE FROM plex_playlists WHERE id = @id AND user_id = @user_id;

-- name: DeletePlaylistItems :exec
DELETE FROM plex_playlist_items WHERE playlist_id = @playlist_id AND user_id = @user_id;

-- name: InsertPlaylistItem :execrows
-- Entries the catalog does not hold as a live item of the library are skipped.
INSERT INTO plex_playlist_items (playlist_id, playlist_item_id, item_id, user_id, position)
SELECT @playlist_id, @playlist_item_id, i.id, i.user_id, @position
FROM library_items i
WHERE i.library_id = @library_id AND i.rating_key = @rating_key AND i.user_id = @user_id AND i.deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- name: DeleteUnseenPlaylists :execrows
DELETE FROM plex_playlists
WHERE library_id = @library_id AND user_id = @user_id AND last_sync_id <> @sync_id;

-- name: ListPlexPlaylists :many
-- A gone library has none, as GetPlexPlaylist finds none under it.
SELECT p.*
FROM plex_playlists p
JOIN tenant_users t ON t.id = p.user_id
JOIN libraries l ON l.id = p.library_id AND l.user_id = p.user_id
WHERE p.library_id = @library_id AND p.user_id = @user_id AND l.gone_at IS NULL
ORDER BY p.title, p.id;

-- name: GetPlexPlaylist :one
SELECT p.*
FROM plex_playlists p
JOIN tenant_users t ON t.id = p.user_id
JOIN libraries l ON l.id = p.library_id AND l.user_id = p.user_id
WHERE p.id = @id AND p.user_id = @user_id AND l.gone_at IS NULL;

-- name: ListPlaylistEntries :many
-- The entries of the user's playlists in one library, or of one playlist
-- when playlist_id is set, in Plex's order.
SELECT e.playlist_id, e.playlist_item_id, i.rating_key
FROM plex_playlist_items e
JOIN plex_playlists p ON p.id = e.playlist_id AND p.user_id = e.user_id
JOIN library_items i ON i.id = e.item_id AND i.user_id = e.user_id
WHERE p.library_id = @library_id AND e.user_id = @user_id
    AND (CAST(@playlist_id AS TEXT) = '' OR e.playlist_id = @playlist_id)
ORDER BY e.playlist_id, e.position;
