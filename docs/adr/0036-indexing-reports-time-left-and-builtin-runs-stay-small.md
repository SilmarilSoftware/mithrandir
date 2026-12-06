# 0036: Indexing reports the time left; the builtin model runs 8 texts at a time in one session

- Status: accepted
- Date: 2026-12-06
- Issue: #491 (change G of the 200k scaling design)

## Context

The builtin embedder indexes about 30 films a second on 4 vCPU, so the
first index of a 200,000-film library takes close to two hours. Since
#501 the index job reads the library in chunks and saves and reports
each batch as it goes, but the page only said "N of M changed films
embedded", with no idea of how long that would take. The design also
asked whether two builtin sessions run faster than one, for the job to
leave a core free for requests, and for a hint that points owners of huge
libraries at a faster model.

## Decision

- `GET /api/v1/libraries/{id}/index` gains `remainingSeconds` while an
  index job runs: the time it has run so far, times the films still to
  embed, divided by the films done (`index.Remaining`), rounded to the
  second. It stays absent for the job's first 10 seconds (the first batch
  includes loading the model) and before the first batch is done. The
  index service takes an injected clock. The library page shows it as
  "about 2 hours left".
- The Embed card on the Models page adds, when the enabled libraries hold
  50,000 films or more and the builtin model is picked, about how long the
  builtin model takes to index them on a 4-core server and that an
  embedding model on Ollama or a cloud provider is much faster.
- The builtin embedder keeps one session. On the 200k load test's own
  film documents (480 films, batches of 32, 4 vCPU), one session embeds
  30 films a second using 3.6 cores; two sessions run in parallel embed 33
  to 35 using 3.9 cores, and three 33 to 35. The ~10% gain comes only from
  the last part of a core, which is what requests have left while an
  index runs, and each session holds its own copy of the model (a few
  hundred MB).
- The builtin embedder runs the network on at most 8 texts at a time,
  sorted by length, whatever batch the index job sends (32). hugot's Go
  backend keeps one compiled graph with dynamic shapes, but its buffer
  pools keep every tensor size they have run until the model is closed,
  and attention buffers grow with batch size times length squared. On the
  load test's film documents (960 films, one session): runs of 32 embed 27
  films a second with a 489 MB live heap and 1.4 GB peak RSS; runs of 8,
  26 to 29 films a second with 177 MB and 0.9 GB. In a 200k builtin index,
  runs of 32 grew the app from 1.55 GB to a 2.05 GB plateau over the first
  13,000 films; with runs of 8 it held at 1.05 to 1.09 GB from 1,300 to
  17,000 films, at about 28 films a second.
- Mithrandir does not cap the builtin model's threads. hugot's Go session
  starts its backend with the fixed config `go`, so the backend's
  `parallelism` option (and `GOMLX_BACKEND`) cannot be set without a fork,
  and lowering `GOMAXPROCS` would slow every request too. One session
  already leaves part of a core idle, and the Go scheduler shares the rest
  with request goroutines.

## Consequences

- An admin watching a long first index sees how long is left, and an
  admin with a huge library is told before it starts that another model
  is faster.
- The estimate assumes the pace stays even; a run that resumes after a
  failure starts its clock again, so its first estimate is from that
  attempt only.
- If hugot later exposes the backend's options, capping the builtin model
  at all cores but one is a small change in `internal/ai`.
