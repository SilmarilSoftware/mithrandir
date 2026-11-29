-- job_runs.scheduled is 1 for a job the sync schedule queued and 0 for one a
-- person or another job started, so the app can say "Synced automatically".
-- Existing runs were all started by hand or by other jobs.

-- +goose Up
ALTER TABLE job_runs ADD COLUMN scheduled INTEGER NOT NULL DEFAULT 0 CHECK (scheduled IN (0, 1));

-- +goose Down
ALTER TABLE job_runs DROP COLUMN scheduled;
