# 0031. A queue per kind of job

Date: 2026-12-06. Status: accepted. Change C of the scaling design Mike
approved on 2026-12-06 (issue #486). Amends [0006](0006-job-runner.md).

## Context

ADR 0006 gave Mithrandir one goqite queue and one runner goroutine, so every
job waited for every other. The load test (#483) showed a chat reply waiting
115 seconds behind a sync of 50,000 films; behind a first index of 200,000
films with the built-in model it would wait close to two hours. Mike asked
for a queue for each kind of work instead of one for all of it.

## Decision

- **The queue is the job type up to its first dot** (`store.JobQueue`):
  `plex` (sync), `index`, `proposals` (categorize), `chat`, `output` (apply,
  update, delete, re-sync and reconcile of a collection or playlist) and
  `outputs` (the new-media step); ADR 0033 added `summary` (the categorize
  summary). A new job type joins the queue of its
  prefix; a new prefix is a new queue. Nothing has to be registered twice.
- **One job of a queue runs at a time, in the order queued. Different queues
  run side by side.** Keeping the `output.` jobs on one queue keeps changes to
  a collection in the order they were asked for.
- Each run records its queue (`job_runs.queue`, migration 0044), so progress,
  retries, the finish and startup recovery find a message on the queue it
  was sent to. Waiting messages moved from the old `jobs` queue in that
  migration.
- `Runner.Run` asks the store which queues have a job ready and gives each
  one a goroutine that runs that queue until it is empty. It looks again
  when a queue goes idle, on `Wake`, and on the poll. It returns only when
  the jobs it started have returned. `Runner.Drain` is unchanged for tests:
  one job at a time on the calling goroutine, the one that has waited
  longest first, whatever its queue.

Three things were only safe because jobs took turns, and are now explicit:

- **Outputs take a turn** (`outputs.turn`). The output jobs, an auto-apply
  addition made by the new-media job and the drift check a sync makes all
  read an output's record and then write to Plex or act on what they read.
  Each waits for the turn and reads the record only once it holds it.
  Otherwise a film added by the rule in the middle of an update would be
  dropped from the record, and a sync could judge an output half way through
  a write.
- **Drift is judged against when the sync started** (#494, migration 0043),
  since a write can now land while a sync is reading Plex.
- **A sync queues an index behind a running one**
  (`Tenant.EnqueueJobUnlessQueued`). An index that is already running may
  have read the library before the sync finished, so only an index still
  waiting stands in for the new one. Asking for an index by hand still
  answers with the one at work. Categorize keeps the old rule: a sync does
  not queue a second run behind a running one, because a second batch of
  proposals nobody asked for is worse than waiting for the next sync.

## Consequences

- A chat reply, an apply and a categorize run no longer wait for a sync or an
  index. They still share the one write connection (ADR 0030), where each
  write waits for one transaction of the other, not for the whole job.
- All users share each queue, so two people's chat turns still take turns.
  That was true before; a queue per user is the next step if it matters.
- Model calls of different jobs now overlap. The built-in embedder runs one
  batch at a time, so a chat search waits for at most the batch an index has
  in flight. Each call is recorded with its job run (`ai_usage.job_run_id`),
  so the cost shown for the last categorize run leaves out a new-media job
  that ran alongside.
- More happens at once, so the after-sync steps can find another job at
  work. The cases are the three above; a new step that reads something a
  different queue writes needs the same care.

## Rejected

- **A pool of workers on one queue.** It would run two syncs, or two changes
  to one collection, at once. Order within a kind of work is worth keeping.
- **Two lanes, interactive and background.** Simpler, but an apply would
  still wait behind a chat turn, and a categorize run behind an index.
- **Naming each type's queue where its handler is registered.** The store
  enqueues, and the runner would have to agree with it; a rule on the type's
  name cannot disagree with itself.
