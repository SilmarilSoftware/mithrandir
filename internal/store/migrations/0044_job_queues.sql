-- A queue per kind of job, so a chat reply no longer waits behind a sync or
-- an index. A run's queue is its type up to the first dot ("plex.sync" is on
-- "plex", "output.apply" on "output"). It is recorded on the run, so a
-- message is always found on the queue it was sent to, whatever later
-- versions name their queues. Waiting messages move from the one old queue,
-- "jobs", to their run's.

-- +goose Up
ALTER TABLE job_runs ADD COLUMN queue TEXT NOT NULL DEFAULT 'jobs' CHECK (queue <> '');
UPDATE job_runs SET queue = CASE WHEN instr(type, '.') > 1 THEN substr(type, 1, instr(type, '.') - 1) ELSE type END;
UPDATE goqite SET queue = (SELECT j.queue FROM job_runs j WHERE j.message_id = goqite.id)
WHERE queue = 'jobs' AND id IN (SELECT message_id FROM job_runs);

-- +goose Down
UPDATE goqite SET queue = 'jobs' WHERE id IN (SELECT message_id FROM job_runs);
ALTER TABLE job_runs DROP COLUMN queue;
