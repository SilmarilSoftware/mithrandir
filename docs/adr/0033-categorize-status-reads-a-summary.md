# 0033. Categorize status reads a summary

Date: 2026-12-06. Status: accepted. Change B of the scaling design Mike
approved on 2026-12-06 (issue #488).

## Context

`GET /api/v1/libraries/{id}/categorize` rebuilt the candidate engine's input
from the whole library and ran `candidates.Discover` on every request, to say
how many groups are left and estimate the next run. At 50,000 films under load
that took 8 to 40 s; at 200,000 about 40 s. The categorize panel loads it on
every job event.

## Decision

- **Each library counts the changes to what the candidate engine reads**
  (`libraries.categorize_inputs`, migration 0047). SQLite triggers move it:
  a finished sync (items and Plex collections only change in a sync, which
  ends by setting `synced_at`), a proposal, its run or its items, a
  remembered verdict, and a managed output. Triggers rather than calls in Go,
  so no write path can forget, now or later.
- **A `summary.categorize` job counts the groups** as a run would (chunked
  library read, Discover, unjudged against the verdicts) and saves
  `categorize_summaries`: groups not yet judged, verdicts remembered and the
  first two batches of unjudged groups, with the inputs count it read before
  it started. A change while it counts leaves the summary stale.
- **Status reads the summary** and the next batch's films by ID: a fixed
  number of queries whatever the library's size. When the summary's count
  is behind the library's, status answers with it anyway, marked `stale`,
  and queues the job (once). The panel reloads when the job finishes.
- The job runs on its own `summary` queue (ADR 0031), so a recount does not
  wait behind a categorize run, and a run does not wait behind a recount.

## Consequences

- Right after a change the panel shows the counts from before for as long as
  the recount takes: well under a second on a small library, about a minute
  at 200,000 films. It says so (`stale`).
- The triggers add one small write to each proposal, verdict or output
  write, and one per sync.
- A column the candidate engine starts reading later needs its table in the
  triggers. The store test that checks every path names them.
