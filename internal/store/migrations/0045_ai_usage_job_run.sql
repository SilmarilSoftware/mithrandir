-- ai_usage names the job run that made each call, so that what a run used is
-- the sum of its own calls. Until now that was read from the time the run
-- took, which stopped being exact when jobs of different queues began to run
-- side by side (ADR 0031). A call made outside a job, such as a provider
-- test from Settings, has no run.
--
-- Jobs ran one at a time before this, so an earlier call belongs to the
-- finished run whose last attempt was under way when it was made; the index
-- on job_runs is only there to find that run quickly. There is no foreign key: a run deleted with its user leaves its calls counted for
-- the provider, under an id that matches nothing.

-- +goose Up
ALTER TABLE ai_usage ADD COLUMN job_run_id TEXT DEFAULT NULL CHECK (job_run_id <> '');
CREATE INDEX idx_job_runs_finished ON job_runs (finished_at, started_at, id);
UPDATE ai_usage SET job_run_id = (
    SELECT j.id FROM job_runs j
    WHERE j.finished_at >= ai_usage.created_at AND j.started_at <= ai_usage.created_at
    ORDER BY j.finished_at
    LIMIT 1);
DROP INDEX idx_job_runs_finished;
CREATE INDEX idx_ai_usage_job_run ON ai_usage (job_run_id, role);

-- +goose Down
DROP INDEX idx_ai_usage_job_run;
ALTER TABLE ai_usage DROP COLUMN job_run_id;
