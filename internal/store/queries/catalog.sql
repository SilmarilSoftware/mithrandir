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

-- name: TurnOnMemberLibraries :exec
-- Turns on every library of a member's connection. A member cannot turn
-- libraries on or off, so none of theirs stays off. An admin's are left as
-- they are.
UPDATE libraries SET enabled = 1, updated_at = @now
WHERE libraries.connection_id = @connection_id AND libraries.user_id = @user_id AND libraries.enabled = 0
    AND EXISTS (SELECT 1 FROM tenant_users m WHERE m.id = @user_id AND m.role = 'member');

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
INSERT INTO library_items (id, user_id, library_id, rating_key, media_type, plex_guid, title, search_title, year, summary, thumb, duration_ms, season_count, episode_count, details_hash, details_id, genre_keys, last_sync_id, first_sync_id, created_at, updated_at)
SELECT @id, l.user_id, l.id, @rating_key, @media_type, @plex_guid, @title, CAST(@search_title AS TEXT), @year, @summary, @thumb, @duration_ms, @season_count, @episode_count, @details_hash, CAST(@details_id AS INTEGER), @genre_keys, @sync_id, @sync_id, @now, @now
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
    season_count = excluded.season_count,
    episode_count = excluded.episode_count,
    details_hash = excluded.details_hash,
    details_id = excluded.details_id,
    -- An item that moves to other details keeps the earlier ones for
    -- search, if they have a vector, until an index is published.
    indexed_details_id = CASE
        WHEN library_items.details_id IS excluded.details_id OR library_items.indexed_details_id IS NOT NULL
            THEN library_items.indexed_details_id
        WHEN EXISTS (SELECT 1 FROM item_vectors v WHERE v.details_id = library_items.details_id)
            THEN library_items.details_id
    END,
    genre_keys = excluded.genre_keys,
    last_sync_id = excluded.last_sync_id,
    deleted_at = NULL,
    updated_at = excluded.updated_at
RETURNING id;

-- name: InsertItemDetails :many
-- Adds a shared details row for each hash, from a JSON array of
-- hex strings, that has none, and returns the rows it added. The caller's
-- own sync computed the hashes from what Plex sent it.
INSERT INTO item_details (hash, created_at)
SELECT unhex(j.value), @now
FROM json_each(CAST(@hashes AS TEXT)) j
WHERE true
ON CONFLICT (hash) DO NOTHING
RETURNING id, hash;

-- name: ListItemDetailsByHash :many
-- The shared details rows with these hashes, for the hashes of a sync that
-- InsertItemDetails found stored already. It returns only their IDs.
SELECT id, hash FROM item_details WHERE hash IN (sqlc.slice(hashes));

-- name: DeleteUnlinkedItemDetails :many
-- Clean-up of shared rows: deletes the first @lim details rows after
-- @after_id that no item of any user links to or is searched by, with
-- their facets, GUIDs and vectors, and returns their IDs. It reads nothing
-- else.
DELETE FROM item_details
WHERE id IN (
    SELECT d.id FROM item_details d
    WHERE d.id > @after_id
      AND NOT EXISTS (SELECT 1 FROM library_items i WHERE i.details_id = d.id)
      AND NOT EXISTS (SELECT 1 FROM library_items i WHERE i.indexed_details_id = d.id)
    ORDER BY d.id
    LIMIT @lim)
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

-- name: InsertItemFacets :exec
-- Writes the facets of shared details rows a sync has just added, from a
-- JSON array of [details_id, kind, value, position].
INSERT INTO item_facets (details_id, kind, value, position)
SELECT json_extract(j.value, '$[0]'), json_extract(j.value, '$[1]'), json_extract(j.value, '$[2]'), json_extract(j.value, '$[3]')
FROM json_each(CAST(@rows AS TEXT)) j
WHERE true
ON CONFLICT DO NOTHING;

-- name: InsertItemGUIDs :exec
-- Writes the GUIDs of shared details rows a sync has just added, from a
-- JSON array of [details_id, guid].
INSERT INTO item_guids (details_id, guid)
SELECT json_extract(j.value, '$[0]'), json_extract(j.value, '$[1]')
FROM json_each(CAST(@rows AS TEXT)) j
WHERE true
ON CONFLICT DO NOTHING;

-- name: ListUnseenItemIDs :many
-- The live items of a library that the sync @sync_id did not see. It reads
-- every item of the library, so the end of a sync runs it on a read
-- connection, outside its write transaction.
SELECT i.id
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.library_id = @library_id AND +i.user_id = @user_id AND i.last_sync_id <> @sync_id AND i.deleted_at IS NULL;

-- name: SoftDeleteUnseenItems :execrows
-- Soft-deletes those of the given items the sync @sync_id still has not
-- seen. The unary + keeps SQLite on the primary key.
UPDATE library_items SET deleted_at = @now, updated_at = @now
WHERE +library_id = @library_id AND +user_id = @user_id AND last_sync_id <> @sync_id AND deleted_at IS NULL
    AND id IN (sqlc.slice(ids));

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
-- The facets of the user's items, read from the details each links to.
SELECT i.id AS item_id, f.kind, f.value
FROM library_items i
JOIN item_facets f ON f.details_id = i.details_id
WHERE +i.user_id = @user_id AND i.id IN (sqlc.slice(item_ids))
ORDER BY i.id, f.kind, f.position;

-- name: ListItemsGUIDs :many
SELECT i.id AS item_id, g.guid
FROM library_items i
JOIN item_guids g ON g.details_id = i.details_id
WHERE +i.user_id = @user_id AND i.id IN (sqlc.slice(item_ids))
ORDER BY i.id, g.guid;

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

-- name: InsertCollectionItems :exec
-- Saves a collection's members from a JSON array of rating keys, in their
-- order. A member is skipped unless the sync @sync_id saw it as an item of
-- the library: the collections are saved before the items the sync did not
-- see are soft-deleted.
INSERT INTO plex_collection_items (collection_id, item_id, user_id, position)
SELECT @collection_id, i.id, i.user_id, j.key
FROM json_each(CAST(@rating_keys AS TEXT)) j
CROSS JOIN library_items i
WHERE i.library_id = @library_id AND i.rating_key = j.value AND i.user_id = @user_id
    AND i.last_sync_id = @sync_id AND i.deleted_at IS NULL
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
-- It starts from the library's collections and finds each item by its key.
SELECT m.collection_id, i.rating_key
FROM plex_collections c
JOIN plex_collection_items m ON m.collection_id = c.id AND m.user_id = c.user_id
JOIN library_items i ON i.id = m.item_id AND +i.user_id = m.user_id
WHERE c.library_id = @library_id AND c.user_id = @user_id AND i.library_id = @library_id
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
-- How many items ListLiveLibraryItems or SearchLiveLibraryItems matches in
-- all. It reads idx_library_items_live, and the facet or collection rows of
-- each item only when that filter is set.
SELECT count(*)
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.user_id = @user_id AND i.library_id = @library_id AND i.deleted_at IS NULL
    AND (CAST(@query AS TEXT) = '' OR instr(i.search_title, @query) > 0)
    AND (CAST(@decade AS INTEGER) = 0 OR (i.year >= @decade AND i.year < @decade + 10))
    AND (CAST(@genre_key AS TEXT) = '' OR instr(CASE WHEN instr(@genre_key, '&') > 0
        THEN replace(replace(i.genre_keys, ' &', '&'), '& ', '&') ELSE i.genre_keys END, @genre_key) > 0)
    AND (CAST(@collection AS TEXT) = ''
        OR (@collection = 'in') = EXISTS (SELECT 1 FROM plex_collection_items m
            WHERE m.item_id = i.id AND m.user_id = i.user_id));

-- name: ListLiveLibraryItems :many
-- A page of a library's live items by title. A non-zero @decade keeps the
-- ten years from it, @genre_key a genre (store.genreKey: it ignores ASCII
-- case), and @collection 'in' or 'none' the items in a Plex collection or in
-- none. It walks
-- idx_library_items_live in title order and stops at the page.
SELECT i.*
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.user_id = @user_id AND i.library_id = @library_id AND i.deleted_at IS NULL
    AND (CAST(@decade AS INTEGER) = 0 OR (i.year >= @decade AND i.year < @decade + 10))
    AND (CAST(@genre_key AS TEXT) = '' OR instr(CASE WHEN instr(@genre_key, '&') > 0
        THEN replace(replace(i.genre_keys, ' &', '&'), '& ', '&') ELSE i.genre_keys END, @genre_key) > 0)
    AND (CAST(@collection AS TEXT) = ''
        OR (@collection = 'in') = EXISTS (SELECT 1 FROM plex_collection_items m
            WHERE m.item_id = i.id AND m.user_id = i.user_id))
ORDER BY i.title, i.id
LIMIT @lim OFFSET @off;

-- name: SearchLiveLibraryItems :many
-- Live items whose search_title contains @query, itself a non-empty search
-- key (store.searchKey), titles that start with it first, then by title,
-- with the filters of ListLiveLibraryItems. The page is picked from
-- idx_library_items_live alone; only its items' rows are read.
SELECT sqlc.embed(i), p.prefix
FROM (
    SELECT j.id, j.user_id, j.title, CAST(instr(j.search_title, @query) = 1 AS INTEGER) AS prefix
    FROM library_items j
    JOIN tenant_users t ON t.id = j.user_id
    WHERE j.user_id = @user_id AND j.library_id = @library_id AND j.deleted_at IS NULL
        AND instr(j.search_title, @query) > 0
        AND (CAST(@decade AS INTEGER) = 0 OR (j.year >= @decade AND j.year < @decade + 10))
        AND (CAST(@genre_key AS TEXT) = '' OR instr(CASE WHEN instr(@genre_key, '&') > 0
            THEN replace(replace(j.genre_keys, ' &', '&'), '& ', '&') ELSE j.genre_keys END, @genre_key) > 0)
        AND (CAST(@collection AS TEXT) = ''
            OR (@collection = 'in') = EXISTS (SELECT 1 FROM plex_collection_items m
                WHERE m.item_id = j.id AND m.user_id = j.user_id))
    ORDER BY prefix DESC, j.title, j.id
    LIMIT @lim OFFSET @off
) p
JOIN library_items i ON i.id = p.id AND i.user_id = p.user_id
ORDER BY p.prefix DESC, p.title, p.id;

-- name: ListItemsFacetValues :many
-- One facet kind's values for each of @ids, in order.
SELECT i.id AS item_id, f.value
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
JOIN item_facets f ON f.details_id = i.details_id AND f.kind = @kind
WHERE +i.user_id = @user_id AND i.id IN (sqlc.slice('ids'))
ORDER BY i.id, f.position;

-- name: ListItemsInStagedProposals :many
-- Those of @ids that are in a proposal waiting for review.
SELECT DISTINCT pi.item_id
FROM proposal_items pi
JOIN proposals p ON p.id = pi.proposal_id AND p.user_id = pi.user_id
JOIN tenant_users t ON t.id = pi.user_id
WHERE pi.user_id = @user_id AND p.state = 'staged' AND pi.item_id IN (sqlc.slice('ids'));

-- name: ListLibraryFilters :many
-- The saved filter counts of a library (migration 0048): genres the most
-- common first.
SELECT f.kind, f.value, f.items
FROM library_filters f
JOIN tenant_users t ON t.id = f.user_id
WHERE f.library_id = @library_id AND f.user_id = @user_id
ORDER BY f.kind, f.items DESC, f.value;

-- name: CountLibraryDecades :many
-- How many live items of a library each decade with a known year has.
SELECT CAST(i.year / 10 * 10 AS INTEGER) AS decade, count(*) AS items
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.user_id = @user_id AND i.library_id = @library_id AND i.deleted_at IS NULL AND i.year > 0
GROUP BY i.year / 10;

-- name: CountLibraryGenres :many
-- How many live items of a library each genre has.
SELECT f.value, count(*) AS items
FROM library_items i
JOIN item_facets f ON f.details_id = i.details_id AND f.kind = 'genre'
JOIN tenant_users t ON t.id = i.user_id
WHERE i.user_id = @user_id AND i.library_id = @library_id AND i.deleted_at IS NULL
GROUP BY f.value;

-- name: DeleteLibraryFilters :exec
DELETE FROM library_filters WHERE library_id = @library_id AND user_id = @user_id;

-- name: InsertLibraryFilters :exec
-- Writes a library's filter counts from a JSON array of [kind, value,
-- items]. The join keeps them on a library of the user.
INSERT INTO library_filters (library_id, user_id, kind, value, items)
SELECT l.id, l.user_id, json_extract(j.value, '$[0]'), json_extract(j.value, '$[1]'), json_extract(j.value, '$[2]')
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
JOIN json_each(CAST(@rows AS TEXT)) j
WHERE l.id = @library_id AND l.user_id = @user_id
ON CONFLICT DO NOTHING;

-- name: GetLiveLibraryItem :one
SELECT i.*
FROM library_items i
JOIN tenant_users t ON t.id = i.user_id
WHERE i.id = @id AND i.library_id = @library_id AND i.user_id = @user_id AND i.deleted_at IS NULL;

-- name: ListItemFacets :many
SELECT f.kind, f.value
FROM library_items i
JOIN item_facets f ON f.details_id = i.details_id
WHERE i.id = @item_id AND i.user_id = @user_id
ORDER BY f.kind, f.position;

-- name: ListItemGUIDs :many
SELECT g.guid
FROM library_items i
JOIN item_guids g ON g.details_id = i.details_id
WHERE i.id = @item_id AND i.user_id = @user_id
ORDER BY g.guid;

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
    AND (CAST(@actor AS TEXT) = '' OR EXISTS (SELECT 1 FROM item_facets f
        WHERE f.details_id = i.details_id AND f.kind = 'actor' AND lower(f.value) = lower(@actor)))
    AND (CAST(@director AS TEXT) = '' OR EXISTS (SELECT 1 FROM item_facets f
        WHERE f.details_id = i.details_id AND f.kind = 'director' AND lower(f.value) = lower(@director)))
    AND (CAST(@genre AS TEXT) = '' OR EXISTS (SELECT 1 FROM item_facets f
        WHERE f.details_id = i.details_id AND f.kind = 'genre' AND lower(f.value) = lower(@genre)))
    AND (CAST(@studio AS TEXT) = '' OR EXISTS (SELECT 1 FROM item_facets f
        WHERE f.details_id = i.details_id AND f.kind = 'studio' AND lower(f.value) = lower(@studio)))
    AND (CAST(@label AS TEXT) = '' OR EXISTS (SELECT 1 FROM item_facets f
        WHERE f.details_id = i.details_id AND f.kind = 'label' AND lower(f.value) = lower(@label)))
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
JOIN library_items i ON i.id = e.item_id AND +i.user_id = e.user_id
WHERE p.library_id = @library_id AND e.user_id = @user_id
    AND (CAST(@playlist_id AS TEXT) = '' OR e.playlist_id = @playlist_id)
ORDER BY e.playlist_id, e.position;
