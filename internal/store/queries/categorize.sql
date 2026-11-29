-- Auto-categorization work rows. Every query joins tenant_users and filters
-- by @user_id.

-- name: AdoptCategorizeResults :exec
-- Moves the library's rows from earlier runs to @job_id, so a run that
-- follows a failed one continues where it stopped.
UPDATE OR IGNORE categorize_results SET job_id = @job_id
WHERE library_id = @library_id AND user_id = @user_id AND job_id <> @job_id
    AND EXISTS (SELECT 1 FROM tenant_users t WHERE t.id = categorize_results.user_id);

-- name: SaveCategorizeResult :execrows
-- The library must be the user's. A group already saved for the job keeps
-- its first row.
INSERT INTO categorize_results (
    job_id, group_key, user_id, library_id, position, outcome, type, title, reason, item_ids, created_at
)
SELECT @job_id, @group_key, l.user_id, l.id, @position, @outcome, @type, @title, @reason, @item_ids, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id
ON CONFLICT (job_id, group_key) DO NOTHING;

-- name: ListCategorizeResults :many
SELECT c.*
FROM categorize_results c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.job_id = @job_id AND c.user_id = @user_id
ORDER BY c.position, c.group_key;

-- name: CountCategorizeResults :one
SELECT count(*) AS judged, CAST(coalesce(sum(c.outcome = 'kept'), 0) AS INTEGER) AS kept
FROM categorize_results c
JOIN tenant_users t ON t.id = c.user_id
WHERE c.library_id = @library_id AND c.user_id = @user_id;

-- name: DeleteCategorizeResults :exec
DELETE FROM categorize_results WHERE library_id = @library_id AND user_id = @user_id;

-- name: SaveCategorizeVerdict :exec
-- Remembers that a group of the user's library was judged, with the items it
-- had. A group judged again replaces its verdict.
INSERT INTO categorize_verdicts (library_id, user_id, group_key, outcome, item_ids, judged_at)
SELECT l.id, l.user_id, @group_key, @outcome, @item_ids, @now
FROM libraries l
JOIN tenant_users t ON t.id = l.user_id
WHERE l.id = @library_id AND l.user_id = @user_id
ON CONFLICT (library_id, user_id, group_key) DO UPDATE
SET outcome = excluded.outcome, item_ids = excluded.item_ids, judged_at = excluded.judged_at;

-- name: ListCategorizeVerdicts :many
SELECT v.group_key, v.item_ids
FROM categorize_verdicts v
JOIN tenant_users t ON t.id = v.user_id
WHERE v.library_id = @library_id AND v.user_id = @user_id;

-- name: CountAutoProposalsInReview :one
-- The library's proposals from auto-categorization that wait for review.
-- A proposal to add a new film to a managed collection does not count.
SELECT count(*)
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
WHERE r.library_id = @library_id AND p.user_id = @user_id AND r.source = 'auto' AND p.state = 'staged'
    AND p.output_id IS NULL;
