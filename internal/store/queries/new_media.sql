-- New-media queries: proposals that add films to a managed collection, and
-- the films a collection's auto-apply rule added. Every query joins
-- tenant_users and filters by @user_id.

-- name: CreateAddProposal :execrows
-- Stages a proposal in the run to add films to a live managed collection of
-- the run's library.
INSERT INTO proposals (id, user_id, run_id, type, title, explanation, target, state, output_id, created_at, updated_at)
SELECT @id, r.user_id, r.id, 'plex_collection', @title, @explanation, 'collection', 'staged', m.id, @now, @now
FROM proposal_runs r
JOIN tenant_users t ON t.id = r.user_id
JOIN managed_outputs m ON m.library_id = r.library_id AND m.user_id = r.user_id
WHERE r.id = @run_id AND r.user_id = @user_id AND m.id = @output_id
    AND m.kind = 'collection' AND m.deleted_at IS NULL;

-- name: CountWaitingAddProposals :one
-- Proposals waiting for review (staged or approved) that add @item_id to
-- the output.
SELECT count(*)
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_items pi ON pi.proposal_id = p.id AND pi.user_id = p.user_id
WHERE p.user_id = @user_id AND p.output_id = @output_id AND pi.item_id = @item_id
    AND p.state IN ('staged', 'approved');

-- name: AppendManagedOutputItem :execrows
-- Records a live item of the output's library as the output's last item,
-- unless it is recorded already.
INSERT INTO managed_output_items (output_id, item_id, user_id, position)
SELECT m.id, i.id, m.user_id,
    coalesce((SELECT max(x.position) FROM managed_output_items x WHERE x.output_id = m.id AND x.user_id = m.user_id), -1) + 1
FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
JOIN library_items i ON i.library_id = m.library_id AND i.user_id = m.user_id
WHERE m.id = @output_id AND m.user_id = @user_id AND i.id = @item_id AND i.deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- name: AppendManagedOutputProposalItems :exec
-- Records the live items of an add proposal after the items of the output
-- it adds to, skipping those recorded already.
INSERT INTO managed_output_items (output_id, item_id, user_id, position)
SELECT m.id, pi.item_id, m.user_id,
    coalesce((SELECT max(x.position) FROM managed_output_items x WHERE x.output_id = m.id AND x.user_id = m.user_id), -1) + 1 + pi.position
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN managed_outputs m ON m.id = p.output_id AND m.user_id = p.user_id
JOIN proposal_items pi ON pi.proposal_id = p.id AND pi.user_id = p.user_id
JOIN library_items i ON i.id = pi.item_id AND i.user_id = pi.user_id
WHERE p.id = @proposal_id AND p.user_id = @user_id AND i.deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- name: InsertAutoAddition :execrows
-- Records that the output's auto-apply rule added @item_id, on behalf of
-- the user who turned the rule on.
INSERT INTO output_auto_additions (id, user_id, output_id, item_id, set_by, created_at)
SELECT @id, m.user_id, m.id, @item_id, m.auto_apply_set_by, @now
FROM managed_outputs m
JOIN tenant_users t ON t.id = m.user_id
WHERE m.id = @output_id AND m.user_id = @user_id;

-- name: ListAutoAdditions :many
-- The films auto-apply rules added and nobody undid, newest first, in
-- outputs that are not deleted.
SELECT a.id, a.output_id, a.item_id, a.created_at, m.library_id, m.title AS output_title,
    i.title AS item_title, i.year AS item_year
FROM output_auto_additions a
JOIN tenant_users t ON t.id = a.user_id
JOIN managed_outputs m ON m.id = a.output_id AND m.user_id = a.user_id
JOIN library_items i ON i.id = a.item_id AND i.user_id = a.user_id
WHERE a.user_id = @user_id AND a.undone_at IS NULL AND m.deleted_at IS NULL
ORDER BY a.created_at DESC, a.id DESC
LIMIT @lim;

-- name: GetAutoAddition :one
-- One addition nobody undid, in an output that is not deleted.
SELECT a.id, a.output_id, a.item_id, a.created_at, m.library_id, m.title AS output_title,
    i.title AS item_title, i.year AS item_year
FROM output_auto_additions a
JOIN tenant_users t ON t.id = a.user_id
JOIN managed_outputs m ON m.id = a.output_id AND m.user_id = a.user_id
JOIN library_items i ON i.id = a.item_id AND i.user_id = a.user_id
WHERE a.id = @id AND a.user_id = @user_id AND a.undone_at IS NULL AND m.deleted_at IS NULL;

-- name: MarkAutoAdditionUndone :execrows
UPDATE output_auto_additions SET undone_at = @now
WHERE output_auto_additions.id = @id AND output_auto_additions.user_id = @user_id
    AND output_auto_additions.undone_at IS NULL
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = output_auto_additions.user_id);
