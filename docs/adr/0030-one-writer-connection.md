# 0030. One write connection, a pool of read connections, and checkpoints

Date: 2026-12-06. Status: accepted. Change A of the scaling design Mike
approved on 2026-12-06 (issue #485).

## Context

The store opened one `database/sql` pool on the SQLite file, and every
connection in it could write. SQLite allows one writer at a time, so a second
writer waited in SQLite's busy handler, which polls and gives up after
`busy_timeout` (5 s). The load test (`make loadtest`, #483) showed what that
costs: at 50,000 films with the API in use, 9 of 19 sign-ins and 16 of 60
small writes failed with `SQLITE_BUSY` during a sync.

The same run grew the write-ahead log to 6.5 GB. SQLite's automatic
checkpoint copies the log into the database file but can only restart the
log when no reader is using it. With requests arriving all the time there is
always a reader, so the log is never restarted and only grows. A long log
also slows every read and write.

## Decision

- **One write connection.** `store.Open` opens a pool limited to a single
  connection (`_txlock=immediate`) and uses it for every write: `inTx`, the
  few hand-written transactions, goqite and migrations. A write waits for
  that connection inside `database/sql`, not in SQLite, so it cannot time out
  with `SQLITE_BUSY`; it waits as long as its context allows. When the
  connection is released, `database/sql` hands it to a write that is already
  waiting before the job that released it can take it again, so a long sync
  delays a small write by one of its transactions, not by all of them.
- **A pool of read connections.** A second pool is opened with
  `query_only(1)`. `inReadTx` and every read outside a transaction use it. In
  WAL mode readers never wait for the writer. A write sent there by mistake
  fails at once instead of contending.
- **Routing.** sqlc's queries run through a small router that sends a
  statement starting with `SELECT` (or a `WITH` that only selects) to the
  read pool and everything else to the writer. A store test compiles every
  generated query with `EXPLAIN` and checks the router against whether
  SQLite opens a write transaction for it.
- **Checkpoints.** After a write transaction commits, if the log file is
  past 64 MB, and after any job finishes, if it is past 4 MB, the store runs
  `PRAGMA wal_checkpoint(TRUNCATE)` on the write connection. It waits for
  readers at most 250 ms (the busy timeout is lowered for the checkpoint and
  restored), which covers reads that take milliseconds. A read that runs for
  seconds blocks the checkpoint however long it waits, so after a blocked
  try the next one waits until the log has grown 16 MB, and that step
  doubles (to at most 1 GB) each time a try is blocked again. The first
  version waited 1 s and retried every 16 MB; under the load test's long
  reads that stalled the sync for 1 s every 300 films. The writer also sets
  `journal_size_limit` to 64 MB. `Store.Checkpoint` is exported for callers
  that want one at a known point.

## Consequences

- A write started inside another write's `inTx` callback, other than through
  the callback's own `q`, would wait forever where it used to fail after 5 s.
  `inTx`'s comment says so; the store had no such call.
- While a checkpoint runs, writes wait (reads do not). Copying 64 MB takes a
  fraction of a second.
- A read that runs for many seconds still blocks the checkpoint, and the log
  grows while it runs: SQLite cannot restart a log that a reader is in. The
  whole-library reads behind categorize status and the index job are such
  reads, so the log stays bounded under load only once change B (#488)
  removes them. Until then this change ends the `SQLITE_BUSY` failures but
  not the log growth.
- Reads still see every committed write: a WAL reader starts from the latest
  commit.
- `database/sql` picks among waiting writes at random, not strictly first
  come first served. No write is starved, but two waiting writes may run in
  either order, as they could before.

## Rejected

- **A longer `busy_timeout`.** It moves the failure, keeps the polling, and
  does nothing for the log.
- **`ANALYZE` or other tuning.** The contention is structural.
- **A background goroutine that checkpoints on a timer.** Checking at commit
  needs no clock, costs one `stat`, and runs exactly when the log grows.
