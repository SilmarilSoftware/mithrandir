-- Job run queries. The runner uses the unscoped queries by run ID; reads for a
-- person go through the tenant_users view and @user_id like every tenant query.

-- name: CreateTenantJobRun :execrows
INSERT INTO job_runs (id, user_id, type, queue, status, message_id, payload, scheduled, created_at, updated_at)
SELECT @id, t.id, @type, @queue, 'queued', @message_id, @payload, @scheduled, @now, @now
FROM tenant_users t
WHERE t.id = @user_id;

-- name: CreateInstanceJobRun :exec
INSERT INTO job_runs (id, user_id, type, queue, status, message_id, payload, created_at, updated_at)
VALUES (@id, NULL, @type, @queue, 'queued', @message_id, @payload, @now, @now);

-- name: GetJobRun :one
SELECT * FROM job_runs WHERE id = @id;

-- name: GetTenantJobRun :one
SELECT j.*
FROM job_runs j
JOIN tenant_users t ON t.id = j.user_id
WHERE j.id = @id AND j.user_id = @user_id;

-- name: ListTenantJobRuns :many
SELECT j.*
FROM job_runs j
JOIN tenant_users t ON t.id = j.user_id
WHERE j.user_id = @user_id
ORDER BY j.created_at DESC, j.id DESC
LIMIT @lim;

-- name: StartJobRun :one
UPDATE job_runs
SET status = 'running', attempts = attempts + 1, started_at = @started_at, updated_at = @started_at
WHERE id = @id AND status IN ('queued', 'running')
RETURNING *;

-- name: UpdateJobRunProgress :one
UPDATE job_runs
SET progress_done = @done, progress_total = @total, updated_at = @now
WHERE id = @id AND status = 'running'
RETURNING message_id, queue;

-- name: FinishJobRun :one
UPDATE job_runs
SET status = @status, error = @error, finished_at = @finished_at, updated_at = @finished_at
WHERE id = @id AND status IN ('queued', 'running')
RETURNING message_id, queue;

-- name: RequeueJobRun :one
UPDATE job_runs
SET status = 'queued', error = @error, updated_at = @now
WHERE id = @id AND status = 'running'
RETURNING message_id, queue;

-- name: ListRunningJobRuns :many
SELECT id, message_id FROM job_runs WHERE status = 'running' ORDER BY created_at, id;

-- name: GetActiveTenantJobRun :one
SELECT j.*
FROM job_runs j
JOIN tenant_users t ON t.id = j.user_id
WHERE j.user_id = @user_id AND j.type = @type AND j.payload = @payload AND j.status IN ('queued', 'running')
ORDER BY j.created_at, j.id
LIMIT 1;

-- name: GetQueuedTenantJobRun :one
-- A job that has not started, or waits for its next attempt.
SELECT j.*
FROM job_runs j
JOIN tenant_users t ON t.id = j.user_id
WHERE j.user_id = @user_id AND j.type = @type AND j.payload = @payload AND j.status = 'queued'
ORDER BY j.created_at, j.id
LIMIT 1;

-- name: GetLatestTenantJobRun :one
SELECT j.*
FROM job_runs j
JOIN tenant_users t ON t.id = j.user_id
WHERE j.user_id = @user_id AND j.type = @type AND j.payload = @payload
ORDER BY j.created_at DESC, j.id DESC
LIMIT 1;

-- name: GetActiveTenantJobRunOfType :one
-- Any queued or running job of the type, whatever its payload.
SELECT j.*
FROM job_runs j
JOIN tenant_users t ON t.id = j.user_id
WHERE j.user_id = @user_id AND j.type = @type AND j.status IN ('queued', 'running')
ORDER BY j.created_at, j.id
LIMIT 1;

-- name: ListReadyJobQueues :many
-- The queues with a message ready to be received, the one whose ready
-- message has waited longest first. It reads goqite's table the way goqite's
-- own receive does: timeouts are RFC 3339 text by the wall clock, and
-- creation times are whole milliseconds, so messages sent in the same one
-- are ordered by when they were inserted.
SELECT queue FROM goqite
WHERE timeout <= strftime('%Y-%m-%dT%H:%M:%fZ') AND received < @max_receive
GROUP BY queue
ORDER BY min(created), min(rowid), queue;

-- name: CountQueuedJobRunsByType :many
-- Instance-wide, for the metrics endpoint: no user's data, only counts.
SELECT type, COUNT(*) AS n FROM job_runs WHERE status = 'queued' GROUP BY type ORDER BY type;

-- name: ListConnectionSyncs :many
-- Every live user's connections with when a job of the type for that
-- connection (its payload is the connection ID) last finished, 0 if never,
-- and whether one is queued or running. It is for the sync schedule, which
-- works across every user and then queues each sync through the user's
-- tenant.
SELECT c.user_id, c.id AS connection_id,
    CAST(coalesce((SELECT max(j.finished_at) FROM job_runs j
        WHERE j.user_id = c.user_id AND j.type = @type AND j.payload = CAST(c.id AS BLOB)), 0) AS INTEGER) AS last_finished_at,
    CAST(EXISTS (SELECT 1 FROM job_runs j
        WHERE j.user_id = c.user_id AND j.type = @type AND j.payload = CAST(c.id AS BLOB)
            AND j.status IN ('queued', 'running')) AS INTEGER) AS active
FROM plex_connections c
JOIN tenant_users t ON t.id = c.user_id
ORDER BY c.user_id, c.id;
