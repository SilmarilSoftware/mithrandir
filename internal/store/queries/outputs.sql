-- Apply and managed output queries. Like every tenant query they join
-- tenant_users and filter by @user_id.

-- name: ListProposalRatingKeys :many
-- The Plex rating keys of a proposal's live items, in order. Items a sync
-- no longer saw are left out.
SELECT i.rating_key
FROM proposal_items pi
JOIN tenant_users t ON t.id = pi.user_id
JOIN library_items i ON i.id = pi.item_id AND i.user_id = pi.user_id
WHERE pi.proposal_id = @proposal_id AND pi.user_id = @user_id AND i.deleted_at IS NULL
ORDER BY pi.position;

-- name: InsertApplyResult :execrows
-- The durable remote result: only for a proposal still in @from_state,
-- applying after a write or apply_uncertain after a reconcile found it.
INSERT INTO proposal_apply_results (proposal_id, user_id, rating_key, created_at, updated_at)
SELECT p.id, p.user_id, @rating_key, @now, @now
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
WHERE p.id = @proposal_id AND p.user_id = @user_id AND p.state = @from_state;

-- name: GetApplyResult :one
SELECT r.*
FROM proposal_apply_results r
JOIN tenant_users t ON t.id = r.user_id
WHERE r.proposal_id = @proposal_id AND r.user_id = @user_id;

-- name: InsertManagedOutput :execrows
-- A managed output from an applied proposal, in the proposal run's library.
INSERT INTO managed_outputs (id, user_id, library_id, kind, rating_key, title, last_proposal_id, last_synced_at, created_at, updated_at)
SELECT @id, p.user_id, r.library_id, p.target, res.rating_key, p.title, p.id, @now, @now, @now
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
JOIN proposal_apply_results res ON res.proposal_id = p.id AND res.user_id = p.user_id
WHERE p.id = @proposal_id AND p.user_id = @user_id AND p.state = 'apply_pending';

-- name: ListManagedOutputs :many
SELECT m.*
FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
WHERE m.user_id = @user_id AND m.deleted_at IS NULL
ORDER BY m.created_at, m.id;

-- name: AbandonApplyClaims :exec
-- At startup no apply is running, so every claim left applying was cut off
-- and may or may not have reached Plex. Instance-wide, like job recovery.
UPDATE proposals SET state = 'apply_uncertain', updated_at = @now
WHERE proposals.state = 'applying'
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = proposals.user_id);

-- name: ListUncertainProposals :many
-- Every live user's apply_uncertain proposals, for startup to reconcile.
SELECT p.id, p.user_id
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
WHERE p.state = 'apply_uncertain'
ORDER BY p.created_at, p.id;

-- name: ListLibraryManagedOutputs :many
-- A library's managed outputs, newest first.
SELECT m.*
FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
WHERE m.library_id = @library_id AND m.user_id = @user_id AND m.deleted_at IS NULL
ORDER BY m.created_at DESC, m.id;

-- name: GetManagedOutput :one
-- A deleted output is not found.
SELECT m.*
FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
WHERE m.id = @id AND m.user_id = @user_id AND m.deleted_at IS NULL;

-- name: ListManagedOutputItems :many
-- The live items Mithrandir recorded for an output, in order.
SELECT i.id, i.title, i.year, i.rating_key
FROM managed_output_items mi
JOIN tenant_users t ON t.id = mi.user_id
JOIN library_items i ON i.id = mi.item_id AND i.user_id = mi.user_id
WHERE mi.output_id = @id AND mi.user_id = @user_id AND i.deleted_at IS NULL
ORDER BY mi.position;

-- name: InsertManagedOutputItemsFromProposal :exec
-- Records an output's items as those of the proposal it was written from.
INSERT INTO managed_output_items (output_id, item_id, user_id, position)
SELECT m.id, pi.item_id, m.user_id, pi.position
FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
JOIN proposal_items pi ON pi.proposal_id = m.last_proposal_id AND pi.user_id = m.user_id
WHERE m.id = @id AND m.user_id = @user_id;

-- name: DeleteManagedOutputEdit :exec
DELETE FROM managed_output_edits WHERE output_id = @output_id AND user_id = @user_id;

-- name: InsertManagedOutputEditItem :execrows
-- The item must be a live item of the output's library.
INSERT INTO managed_output_edits (output_id, item_id, user_id, position)
SELECT m.id, i.id, m.user_id, @position
FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
JOIN library_items i ON i.library_id = m.library_id AND i.user_id = m.user_id
WHERE m.id = @output_id AND m.user_id = @user_id AND i.id = @item_id AND i.deleted_at IS NULL;

-- name: ListManagedOutputEditItems :many
-- The live items an edit of an output asks for, in order.
SELECT i.id, i.title, i.year, i.rating_key
FROM managed_output_edits e
JOIN tenant_users t ON t.id = e.user_id
JOIN library_items i ON i.id = e.item_id AND i.user_id = e.user_id
WHERE e.output_id = @output_id AND e.user_id = @user_id AND i.deleted_at IS NULL
ORDER BY e.position;

-- name: DeleteManagedOutputItems :exec
DELETE FROM managed_output_items WHERE output_id = @output_id AND user_id = @user_id;

-- name: MoveManagedOutputEdit :exec
-- Makes an edit's items the output's recorded items.
INSERT INTO managed_output_items (output_id, item_id, user_id, position)
SELECT e.output_id, e.item_id, e.user_id, e.position
FROM managed_output_edits e
JOIN tenant_users t ON t.id = e.user_id
WHERE e.output_id = @output_id AND e.user_id = @user_id;

-- name: MarkManagedOutputWritten :execrows
UPDATE managed_outputs SET last_synced_at = @now, updated_at = @now
WHERE managed_outputs.id = @id AND managed_outputs.user_id = @user_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = managed_outputs.user_id);

-- name: MarkManagedOutputDeleted :execrows
UPDATE managed_outputs SET deleted_at = @now, updated_at = @now
WHERE managed_outputs.id = @id AND managed_outputs.user_id = @user_id
    AND managed_outputs.deleted_at IS NULL
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = managed_outputs.user_id);

-- name: GetMirroredCollectionID :one
-- The library's Plex collection with @rating_key, as the last sync saw it.
SELECT c.id
FROM plex_collections c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.library_id = @library_id AND c.rating_key = @rating_key AND c.user_id = @user_id;

-- name: ListMirroredCollectionItems :many
-- The live items the last sync saw in a Plex collection, in Plex's order.
SELECT i.id, i.title, i.year
FROM plex_collection_items m
JOIN tenant_users t ON t.id = m.user_id
JOIN library_items i ON i.id = m.item_id AND i.user_id = m.user_id
WHERE m.collection_id = @collection_id AND m.user_id = @user_id AND i.deleted_at IS NULL
ORDER BY m.position;

-- name: DeleteGoneManagedOutputItems :exec
-- Drops the recorded items of an output that left the library.
DELETE FROM managed_output_items
WHERE managed_output_items.output_id = @output_id AND managed_output_items.user_id = @user_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = managed_output_items.user_id)
    AND EXISTS (
        SELECT 1 FROM library_items i
        WHERE i.id = managed_output_items.item_id AND i.user_id = managed_output_items.user_id
            AND i.deleted_at IS NOT NULL
    );

-- name: ListAdoptableCollections :many
-- The library's regular (not smart) Plex collections, as the last sync saw
-- them, that Mithrandir does not manage (or once managed).
SELECT c.id, c.rating_key, c.title
FROM plex_collections c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.library_id = @library_id AND c.user_id = @user_id AND c.smart = 0
    AND NOT EXISTS (
        SELECT 1 FROM managed_outputs m
        WHERE m.user_id = c.user_id AND m.library_id = c.library_id AND m.kind = 'collection' AND m.rating_key = c.rating_key
    )
ORDER BY c.title, c.id;

-- name: ListAdoptablePlaylists :many
-- The user's own playlists the last sync saw under the library and under no
-- other, that Mithrandir does not manage (or once managed) in any library.
SELECT p.id, p.rating_key, p.title
FROM plex_playlists p
JOIN tenant_users t ON t.id = p.user_id
WHERE p.library_id = @library_id AND p.user_id = @user_id
    AND NOT EXISTS (
        SELECT 1 FROM plex_playlists o
        WHERE o.user_id = p.user_id AND o.rating_key = p.rating_key AND o.library_id <> p.library_id
    )
    AND NOT EXISTS (
        SELECT 1 FROM managed_outputs m
        WHERE m.user_id = p.user_id AND m.kind = 'playlist' AND m.rating_key = p.rating_key
    )
ORDER BY p.title, p.id;

-- name: GetMirroredPlaylistID :one
-- The user's own playlist with @rating_key under the library, as the last
-- sync saw it.
SELECT p.id
FROM plex_playlists p
JOIN tenant_users t ON t.id = p.user_id
WHERE p.library_id = @library_id AND p.rating_key = @rating_key AND p.user_id = @user_id;

-- name: ListMirroredPlaylistItems :many
-- The live items the last sync saw in one of the user's playlists, in
-- Plex's order, once each.
SELECT i.id, i.title, i.year
FROM plex_playlist_items e
JOIN tenant_users t ON t.id = e.user_id
JOIN library_items i ON i.id = e.item_id AND i.user_id = e.user_id
WHERE e.playlist_id = @playlist_id AND e.user_id = @user_id AND i.deleted_at IS NULL
GROUP BY i.id
ORDER BY min(e.position);

-- name: InsertAdoptedOutput :execrows
-- A managed output for an existing Plex collection or playlist, in a live
-- library of the user. Nothing was written to Plex, so last_synced_at stays
-- null. A playlist is managed in one library at most.
INSERT INTO managed_outputs (id, user_id, library_id, kind, rating_key, title, created_at, updated_at)
SELECT @id, l.user_id, l.id, @kind, @rating_key, @title, @now, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id AND l.gone_at IS NULL
    AND NOT EXISTS (
        SELECT 1 FROM managed_outputs m
        WHERE m.user_id = l.user_id AND m.kind = 'playlist' AND @kind = 'playlist' AND m.rating_key = @rating_key
    )
ON CONFLICT DO NOTHING;

-- name: InsertManagedOutputItemByKey :execrows
-- Records the live item of the output's library with @rating_key.
INSERT INTO managed_output_items (output_id, item_id, user_id, position)
SELECT m.id, i.id, m.user_id, @position
FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
JOIN library_items i ON i.library_id = m.library_id AND i.user_id = m.user_id
WHERE m.id = @output_id AND m.user_id = @user_id AND i.rating_key = @rating_key AND i.deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- name: EnableManagedOutputAutoApply :execrows
-- Turns a managed collection's auto-apply rule on at the user's request,
-- recording who and when and clearing why it last turned off.
UPDATE managed_outputs SET auto_apply = 1, auto_apply_set_by = @user_id, auto_apply_set_at = @now,
    auto_apply_off_reason = NULL, auto_apply_off_at = NULL, updated_at = @now
WHERE managed_outputs.id = @id AND managed_outputs.user_id = @user_id
    AND managed_outputs.kind = 'collection' AND managed_outputs.deleted_at IS NULL
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = managed_outputs.user_id);

-- name: DisableManagedOutputAutoApply :execrows
-- Turns a managed collection's auto-apply rule off at the user's request.
UPDATE managed_outputs SET auto_apply = 0, auto_apply_set_by = NULL, auto_apply_set_at = NULL,
    auto_apply_off_reason = NULL, auto_apply_off_at = NULL, updated_at = @now
WHERE managed_outputs.id = @id AND managed_outputs.user_id = @user_id
    AND managed_outputs.kind = 'collection' AND managed_outputs.deleted_at IS NULL
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = managed_outputs.user_id);

-- name: TurnOffManagedOutputAutoApply :execrows
-- Turns an output's auto-apply rule off by itself, recording why. An
-- output whose rule is off is left as it is.
UPDATE managed_outputs SET auto_apply = 0, auto_apply_off_reason = @reason, auto_apply_off_at = @now, updated_at = @now
WHERE managed_outputs.id = @id AND managed_outputs.user_id = @user_id AND managed_outputs.auto_apply = 1
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = managed_outputs.user_id);

-- name: TurnOffConnectionAutoApply :many
-- Turns off, recording why, the auto-apply rule of every output in the
-- user's libraries on a server, and returns the outputs it turned off.
UPDATE managed_outputs SET auto_apply = 0, auto_apply_off_reason = @reason, auto_apply_off_at = @now, updated_at = @now
WHERE managed_outputs.user_id = @user_id AND managed_outputs.auto_apply = 1
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = managed_outputs.user_id)
    AND EXISTS (
        SELECT 1 FROM libraries l
        WHERE l.id = managed_outputs.library_id AND l.user_id = managed_outputs.user_id AND l.connection_id = @connection_id
    )
RETURNING id;
