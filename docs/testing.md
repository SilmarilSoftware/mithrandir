# Testing

How Mithrandir is tested, and the rules every test follows. The design is in
[architecture.md](architecture.md). Commands are in `AGENTS.md`.

## Rules

- **No network but the owned fakes.** Tests never call a real Plex or a real
  model. They talk to `fakeplex` and `fakellm`, in process or as binaries.
  The only exceptions are the opt-in suites below that need a key or the
  Railway Plex server, and they never run in required CI.
- **No wall-clock sleeps.** Inject the clock, IDs and randomness; drain the
  job queue on demand.
- **Never skip, delete or weaken a test to get green.** Fix the code, or stop
  and ask.
- **Test at the lowest layer that proves the behaviour**, and add a browser
  test only for a user journey.
- **Table-driven Go tests**, a real temporary SQLite database for anything
  that touches the store, and `-race` always.

## The fakes

- **fakeplex** (`internal/fakeplex`, `cmd/fakeplex`) serves plex.tv (PIN,
  user, resources) and a Plex Media Server (`/identity`, sections, paged
  movies, TV, collections, playlists, posters) from JSON fixtures in
  `testdata/fakeplex`. It records every write and can inject failures
  (timeouts after a write, 401, 503) to test apply recovery. It implements
  every call the Plex client makes, and `fakeplex.Generate` makes libraries of
  any size for the load test.
- **fakellm** (`internal/fakellm`, `cmd/fakellm`) speaks the
  OpenAI-compatible API and Ollama's native API. Chat replies follow a
  per-test script in `testdata/fakellm` ("call `search_library` with X, then
  `draft_proposal` with Y"); embeddings are deterministic, so search results
  are stable.
- **Demo mode** (`mithrandir --demo`) runs the whole app on the same fakes,
  and the browser tests use it.
- When a real chat goes wrong, save its requests and replies as a fakellm
  script and add it as a regression test.

## Layers

| Layer | Covers | Runs against | When |
| --- | --- | --- | --- |
| Unit | Candidate engine, budgets, state machines, schema builders, drift | Plain Go | Every PR (`make test`) |
| Store | Every query, tenancy isolation, query plans, migrations | Real temporary SQLite | Every PR (`make test`, `make migrate-check`) |
| API | Each endpoint: auth, CSRF, owner vs shared user, 404 for foreign IDs | In-process server, fakeplex, fakellm | Every PR (`make test`) |
| Workflow | Sync, index, categorize, review, apply; chat, draft, stage; shared user playlists; failures during apply | Same wiring, queue drained | Every PR (`make test`) |
| Web unit | Components and stores | Vitest, Testing Library, jsdom, `fetch` stubbed | Every PR (`make web-check`) |
| End to end | One browser journey per feature, no API mocking, desktop and a 390px phone | Built binary, fakes, Playwright | Every PR (`make e2e`) |
| Image smoke | The image starts, migrates `/config`, passes `/readyz`, syncs once | Built image, fakes | Every push to main (`make image-smoke`) |
| Plex contract | fakeplex still matches real Plex: reads, plus collection and playlist writes | fakeplex on every PR; the Railway Plex test server nightly | `make contract-plex`; `harness.yml` (never required) |
| Provider contract | Each model provider against recorded responses | Recordings in `testdata/providers`; live APIs when a key is set | Every PR (recordings), nightly (live) |
| Embedding eval | Recall@10 and speed of embedding models | `testdata/evals/embeddings`, builtin model, optional Ollama | By hand (`make eval-embeddings`) |
| Load test | Sync, index, categorize and API latency at 5k to 200k+ films | Built binary, generated fakeplex library | By hand (`make loadtest`) |

Store tests each get their own database, copied from one the package
migrated once (`openTest`), so they run with `t.Parallel()`. Tests in other
packages get the same with `storetest.Open`; never migrate per test. A migration
test migrates its copy down and up again. Size a batch with a field the test
can shrink, not with thousands of rows.

Required PR checks are lint, generated, go-test, coverage, migrations,
image, e2e, provider-contract, security and ai-review. `image` runs on main
pushes only and is skipped, so passing, on a pull request. The security
checks are listed under "Security checks" below. PR CI should stay under about ten
minutes. Anything that reaches a system Mithrandir does not control reports
drift but never blocks a merge.

### Coverage

`make coverage` runs the Go tests with `-coverpkg=./...`, so code tested
through the API counts, and fails unless:

- at least 90% of the statement lines a change adds or edits in product code
  run in some test; the summary lists the lines that don't. Code that only
  moved, in a renamed file or a block git finds moved (even re-indented),
  is not counted as added; a line edited on the way is. And
- product coverage stays at `COVERAGE_FLOOR` in the Makefile (90%). Raise it
  as coverage grows; never lower it to get a change through.

Product code is `cmd/mithrandir` and `internal/...`, without the fakes, the
load test, build tools, test helpers and generated sqlc code. CI's
`coverage` job runs it on every change to Go code.

Error paths are covered by store-failure walks: `storetest.BreakTable`
renames a table away, and the walk breaks each table in turn under every API
operation (`internal/httpapi/store_failure_test.go`) and under each kind of
job (sync and outputs there, and in `index`, `chat` and `categorize`). A
failure must never reach the browser as anything but a bare 500, and a job
must end recorded with a reason, never in a panic. They check error paths,
not concurrency, so they carry `//go:build !race`: `make coverage` runs them,
`make test` does not.

### Tests that guard the design

Some rules in [architecture.md](architecture.md) are enforced by tests. Keep them passing
rather than working around them:

- Every API operation has a row in `accessRules` saying who may call it
  (public, signed in, admin only), and is checked against it: signed out gets
  401, an unsafe method without the CSRF token 403, a member on an admin route
  404, and an ID no row has 404 (`internal/httpapi/access_rules_test.go`). A
  new route without a row fails.
- Only `internal/ai` imports Genkit (`internal/buildtools`).
- Pinned tools stay pinned and run through `go tool` (`internal/buildtools`).
- Every query that reads shared item details joins from the tenant's own
  items, and every query that filters by item uses an item index
  (`internal/store`).
- Theme colours and contrast pairs hold in both palettes
  (`web/src/app.css.test.ts`), and every linked brand icon ships.
- Every page fits a 390px phone (`web/e2e/journey.spec.ts`, `phone` project).
- Generated code (sqlc, `api/openapi.json`, the web client,
  `THIRD_PARTY_NOTICES`) matches its source (`make gen-check`).

## Browser tests

Playwright tests live in `web/e2e`. Each spec starts its own built binary in
demo mode with a fresh database, signs in through the fake Plex page and uses
the real API. `journey.spec.ts` runs the whole product path in the `chromium`
project and again in the `phone` project at 390px. Find elements by role and
accessible name, never by class. A new page joins the journey, or at least its
Settings loop.

Specs import `test` and `expect` from `web/e2e/fixtures.ts`, which prints every
open page's URL and accessibility tree to the log when a test fails, since CI's
trace artifacts can't always be downloaded. Before leaving a page or toggling
something an action changes, wait for what the action shows when it is done
(a Connected badge, a closed step): CI runners are shared and slow down.

In a cloud container, run them with
`PLAYWRIGHT_CHROMIUM_PATH=/opt/pw-browsers/chromium make e2e`.

## Real Plex and the test harness

The suites that need real servers run on the Railway test harness, never in
required CI. Three services sit in Railway's `production` environment:
`plex-test`, a claimed `plexinc/pms-docker` server (`deploy/plex-test`)
seeded by `cmd/plexseed` from `testdata/plex-seed`; `ollama-test`, an
Ollama that sleeps when idle; and `mithrandirtest` (`cmd/mithrandirtest`,
`deploy/harness`), the run service. Only the run service has a public
address, and it needs `HARNESS_KEY`. Plex and Ollama are reached on
Railway's private network, and Mithrandir reaches Plex the way it does in
a home: through the connections plex.tv lists for the server.

`make harness SUITE=plex` uploads the working tree to the run service and
streams the suite's log. The same command runs on a laptop and in CI, and
it needs only `HARNESS_URL` and `HARNESS_KEY`. The service runs `make
harness-suite` with the test tokens (`PLEX_TEST_OWNER_TOKEN`,
`PLEX_TEST_SHARED_TOKEN`) kept on Railway, one suite at a time: while it is busy it answers 409 and
`make harness` waits its turn (up to `HARNESS_WAIT` seconds, 45 minutes by
default).
`harness.yml` runs every suite nightly, one by hand, and on a pull request
the suites its changes touch (`plex` for Plex code, `model` for
`internal/ai`, `plex-journey` for its spec, all of them for the harness
itself), with the key in the `mithrandir / plex-test` GitHub environment. A
failed nightly run opens or updates one issue.

- `plex`: health (the server answers, the token is valid, plex.tv lists the
  server and one of its connections answers from inside Railway), seed,
  then the Plex contract suite. Writes run only with
  `MITHRANDIR_CONTRACT_PLEX_WRITES=disposable`, which only this suite sets.
- `model`: pulls the suggested small models (`qwen3:1.7b`,
  `embeddinggemma`, `qwen3-embedding:0.6b`), then runs
  `TestContractOllama*`: chat, streaming, tools, structured output asked for
  in the prompt, and embeddings that rank a matching film first. Those tests
  skip without `MITHRANDIR_CONTRACT_OLLAMA_URL`. The suite runs copies of
  the models with `num_thread` set to the container's CPU limit, because
  llama.cpp counts the host's cores instead.
- `plex-journey`: the owner's browser journey (`plex-real.spec.ts`) with
  nothing fake. The run builds Mithrandir from the uploaded tree and starts
  it in real mode for that run only. The owner signs in, connects the test
  server, syncs, auto-categorizes, adds the first proposed collection to
  Plex, then asks chat which Keaton films the library holds. The image
  holds Node, a warm pnpm store and Chromium for it.
- `perf`: nightly only. The load test at 50,000 films (`PERF_SIZES`) on
  the run service, which keeps the machine the same from night to night.
  `harness.yml` compares each phase and each probe's p95 with the median
  of the last 14 nights (`internal/loadtest/cmd/perfcheck`, history kept 30
  days in the Actions cache), and fails on one more than 15% slower, past
  a floor of 2 seconds for a phase and 50 ms for a probe.

- The accounts are throwaway plex.tv accounts that own nothing but the test
  server.
- Write tests name what they create `mithrandir-test-<run id>-…` and delete
  it; the seed step also removes leftovers older than a day.
- The journey approves the plex.tv PIN by presenting as Plex Web with the
  test owner's token. Sign-in code has no test-only path.
- One run streams over one request, which Railway's edge ends after 15
  minutes, so a suite must fit in that (`perf` at 50,000 films takes about
  5). Next: the live `providers` contracts.

The runbook for the servers is in `docs/factory.md`.

## Security checks

Every pull request runs these, and each fails its job (Grype on main only):

- **gosec**, inside `make lint`. Fix a finding, or keep it with
  `//nolint:gosec // <rule>: <why it is safe>` on that line. Test files are
  exempt.
- **gitleaks** (`make secrets`) scans every commit behind the checked-out
  commit for tokens and keys. Other branches are left to their own check, so
  one branch never fails another's.
- **govulncheck** and **pnpm audit** (`make web-audit`) for known
  vulnerabilities in Go modules and shipped web packages.
- **Grype** (`make image-scan`) scans the built image and fails on a high or
  critical vulnerability that has a fix. Trivy is not used: its releases were
  compromised in March 2026.

## Evidence on each pull request

When ci finishes, the `evidence` workflow keeps one comment on the pull
request up to date: every job's result and time for the latest push, then any
Markdown a ci job uploaded as an `evidence-<name>` artifact. To add proof from
a job, write a short `.md` file and upload it under that name. Fork pull
requests get no comment.

## Model providers

`make contract-providers` replays the recordings in `testdata/providers`.
With a provider key set (for Anthropic,
`MITHRANDIR_CONTRACT_ANTHROPIC_KEY`) it calls the live API instead, and with
`MITHRANDIR_CONTRACT_RECORD=1` it rewrites the recordings. Recordings never
store headers or keys. The nightly workflow runs the live suites and opens an
issue on drift.

## Performance budgets

Every pull request checks performance with counts, not timings,
so the result never depends on how busy the runner is:

- **Queries per read.** `TestReadsStayInTheirQueryBudget` calls every read
  the API serves, as an admin with a row behind every ID, and counts the
  store statements each runs. Each must equal its budget in
  `testdata/budgets/queries.json`: more is a regression; fewer means the
  budget comes down. A read must also run the same count for a library twice
  the size, which catches a query per film. A new route needs a budget.
  `make budgets` rewrites the file; the diff shows the reviewer what changed.

Plan tests (every item query uses an index) are under "Tests that guard the
design". Real timings are the load test's job.

## Load test

`make loadtest` measures Mithrandir against very large synthetic libraries:
how long sync, indexing and categorizing take, the memory and disk they use,
and whether the API stays responsive meanwhile. It is a manual step, never
CI; a 200,000-film run takes most of an hour.

```sh
make loadtest                          # 5,000 films, fake embedder
make loadtest SIZES=5k,50k,200k        # several sizes, one report
make loadtest SIZES=20k+3k             # 20,000 films and 3,000 TV shows
make loadtest SIZES=50k EMBED=builtin  # index with the real builtin model
make loadtest SIZES=200k USERS=2       # then a second user of the same server
```

The report goes to `bin/loadtest/<time>/report.md`, with `report.json` and
each run's app log beside it. `internal/loadtest` generates the library,
serves it from fakeplex with fakellm on loopback, runs the built binary as its
own process, and times the phases (sync, index, idle, categorize, resync,
reindex, and a second user's sync and index) while probes call the API as a
browser would, reporting p50, p95 and max per phase. Compare runs on the same
machine; the generator shares it with the app.
