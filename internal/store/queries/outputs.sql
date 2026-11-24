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
-- The durable remote result: only for a proposal that is still applying.
INSERT INTO proposal_apply_results (proposal_id, user_id, rating_key, created_at, updated_at)
SELECT p.id, p.user_id, @rating_key, @now, @now
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
WHERE p.id = @proposal_id AND p.user_id = @user_id AND p.state = 'applying';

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
WHERE m.user_id = @user_id
ORDER BY m.created_at, m.id;
