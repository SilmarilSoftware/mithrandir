-- Reads for the home summary. Each one covers all of the user's libraries,
-- so the summary costs the same number of queries however many there are.

-- name: ListActiveTenantJobRuns :many
-- The user's queued and running jobs of every type, oldest first.
SELECT j.*
FROM job_runs j
JOIN tenant_users t ON t.id = j.user_id
WHERE j.user_id = @user_id AND j.status IN ('queued', 'running')
ORDER BY j.created_at, j.id;

-- name: ListLastFinishedTenantJobRuns :many
-- The user's latest finished job of each type and payload, for the given
-- types; latest by finished_at, as TenantLastJobRunAIUsage orders them. It
-- ranks the jobs in one pass: job history only grows, so looking for a later
-- job for each one took seconds after 10,000 jobs.
SELECT j.*
FROM job_runs j
WHERE j.id IN (
    SELECT f.id FROM (
        SELECT r.id, row_number() OVER (PARTITION BY r.type, r.payload ORDER BY r.finished_at DESC, r.id DESC) AS newest
        FROM job_runs r
        JOIN tenant_users t ON t.id = r.user_id
        WHERE r.user_id = @user_id AND r.type IN (sqlc.slice('types')) AND r.finished_at IS NOT NULL
    ) f
    WHERE f.newest = 1)
ORDER BY j.finished_at, j.id;

-- name: ListTenantEmbeddingIndexes :many
-- Every library's building and ready indexes.
SELECT x.*
FROM library_embedding_indexes x
JOIN tenant_users t ON t.id = x.user_id
WHERE x.user_id = @user_id
ORDER BY x.library_id, x.state;

-- name: CountStagedProposalsByLibrary :many
-- Staged proposals of each live library. A collection proposal counts only
-- on a server Plex last reported the user owns, as review lists them.
SELECT r.library_id, CAST(count(*) AS INTEGER) AS staged
FROM proposals p
JOIN tenant_users t ON t.id = p.user_id
JOIN proposal_runs r ON r.id = p.run_id AND r.user_id = p.user_id
JOIN libraries l ON l.id = r.library_id AND l.user_id = r.user_id
JOIN plex_connections c ON c.id = l.connection_id AND c.user_id = l.user_id
WHERE p.user_id = @user_id AND p.state = 'staged' AND l.gone_at IS NULL
    AND (p.target = 'playlist' OR c.role = 'owner')
GROUP BY r.library_id
ORDER BY r.library_id;
