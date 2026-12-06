# 0006. Job runner on goqite, with job_runs as the record

Date: 2026-11-23. Status: accepted. Amended by
[0031](0031-a-queue-per-kind-of-job.md): a queue and a runner goroutine per
kind of job replace the single queue and goroutine described here.

## Context

The spec puts background work on goqite with a `job_runs` table for history,
progress and errors, lets goqite recover in-flight jobs at startup, and asks
that tests drain the queue on demand. goqite stores messages with wall-clock
visibility timeouts and its own receive counter, and its `jobs` package runs
handlers on goroutines with no synchronous mode.

## Decision

- goqite's SQLite schema (v0.4.0) is copied into a Goose migration, so the
  queue table is versioned like every other table. Only `internal/store`
  touches the queue; enqueueing writes the goqite message and the `job_runs`
  row in one transaction.
- A message's body is only the run ID. `job_runs` is the record people see:
  owner (or none for instance jobs), type, status (`queued`, `running`,
  `succeeded`, `failed`), payload, attempts, progress done and total, last
  error, timestamps. Finishing a run deletes its message.
- `internal/jobs` has its own small runner instead of goqite's `jobs`
  package. It counts attempts in `job_runs` (default 3), retries with a
  backoff (default 30s × attempt), treats a handler panic as a failed
  attempt, and fails at once on an error wrapped with `jobs.Permanent`.
- Visibility is 5 minutes and every progress report extends it.
- Startup calls `Recover`, which puts every run still marked `running` back
  in the queue, ready at once, instead of waiting out the visibility timeout.
  A run cut off by shutdown is left `running` for that reason. A run that
  keeps being interrupted fails once it passes the attempt limit.
- Tests call `Runner.Drain`, which runs ready jobs on the calling goroutine
  until none is ready. Tests set the backoff to zero so retries run in the
  same call; nothing waits on the clock. `Run` polls (1s) for production and
  `Wake` skips the wait after an enqueue.

## Consequences

goqite's own timestamps use the wall clock and are not covered by the
injected clock; `job_runs` timestamps are. One runner goroutine runs jobs one
at a time; parallel workers can come later if a job type needs them.
Upgrading goqite means checking its schema against this migration.
