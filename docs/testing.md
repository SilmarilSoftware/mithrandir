# Testing

**Every pull request proves itself.** It shows that the change works, stays
fast and stays secure, with its checks as the proof instead of a reviewer's
trust. Real Plex and real models are tested too, on a private test
harness.

The design is in [architecture.md](architecture.md). Commands are in
`AGENTS.md`.

## Checks at each stage

```mermaid
flowchart LR
    subgraph C [While you code]
        c1[make check]
    end
    subgraph P [Every pull request]
        p1[Required CI]
        p2[Harness suites its files touch]
        p3[Codex review]
    end
    subgraph M [Every push to main]
        m1[CI checks for changed files]
        m2[Image build, smoke test and Grype scan]
        m3[Dry run for release changes]
    end
    subgraph N [Nightly]
        n1[Every harness suite]
        n2["Load test, 50k films"]
    end
    subgraph H [By hand]
        h1[Load test]
        h2[Live provider contracts]
        h3[Embedding eval]
    end
    C --> P --> M --> N --> H
```

- **While you code:** `make check` runs the same format, lint, generated-code
  and test steps as CI, against the fakes only.
- **Every pull request:** required CI proves the change works, stays fast and
  stays secure (below). The harness runs the real-server suites the change
  touches. Codex reviews the diff against the rules in `AGENTS.md`.
- **Every push to main** builds the multi-platform image, including docs-only
  merges. The amd64 image must pass the smoke test and Grype scan before
  CI can publish the same build as `edge`. Changes to the app or its release
  tooling also trigger a release dry run.
- **Nightly:** every harness suite runs against real Plex and real models. A
  failure opens or updates one issue. The `perf` suite runs the load test
  at 50,000 films and fails on a slowdown, so real timings are tracked
  without anyone starting them.
- **By hand:** the load test at other sizes (such as 200,000 films), the live
  provider APIs and the embedding eval.

### What a pull request proves

```mermaid
flowchart LR
    PR([Pull request]) --> W & F & S
    subgraph W [It works]
        direction TB
        w1[Go tests, race detector on]
        w2[Coverage: 90% of changed lines]
        w3[Browser journeys, desktop and phone]
        w4[Migrations down and up]
        w5[Generated code matches its source]
        w6[Providers match their recordings]
    end
    subgraph F [It stays fast]
        direction TB
        f1[Query budget for every read]
        f2[Every item query uses an index]
    end
    subgraph S [It stays secure]
        direction TB
        s1[gosec, gitleaks]
        s2[govulncheck, pnpm audit]
        s3[Access rule for every route]
    end
    PR --> R[Codex review against the rules]
    W & F & S & R --> M([Merge])
```

The `changes` job selects [checks by file](factory.md#ci-speed). Secret
scanning always runs. For changes to the README, install guide, homepage or
Unraid template, `make repo-check` checks their consistency without fetching
the model or running the full Go suite.

A pull request should finish in about ten minutes. The required checks are
`lint`, `generated`, `go-test`, `coverage`, `migrations`, `image`, `e2e`,
`provider-contract`, `security` and `harness`. A skipped job counts as passing.
`harness` runs only the real-server suites the change touches. `image` runs
only on main. Every Codex review thread must be resolved too.

**The proof** is the checks list on the pull request. The `coverage` job's
summary page shows the changed lines' coverage and any changed line no test
runs.

## The layers

```mermaid
flowchart LR
    U["Unit and store<br/>Go, real SQLite"] --> A["API and workflow<br/>in-process, fakes"] --> B["Browser<br/>Playwright, demo mode"] --> H["Real servers<br/>harness, load test"]
    many([many, fast, every PR]) -.- U
    H -.- few([few, slow])
```

| Layer | Covers | Runs against | Command |
| --- | --- | --- | --- |
| Unit | Candidate engine, budgets, state machines, drift | Plain Go | `make test` |
| Store | Every query, tenancy, query plans, migrations | Real temporary SQLite | `make test`, `make migrate-check` |
| API | Each endpoint: auth, CSRF, owner or shared user, 404 for foreign IDs | In-process server, fakes | `make test` |
| Workflow | Sync, index, categorize, review, apply, chat, playlists, failed applies | Same wiring, queue drained | `make test` |
| Web unit | Components and stores | Vitest, jsdom | `make web-check` |
| Browser | One journey per feature, desktop and a 390px phone | Built binary, fakes, Playwright | `make e2e` |
| Image smoke | The image starts, migrates `/config`, passes `/readyz` | Built image | `make image-smoke` (main) |
| Contracts | fakeplex matches real Plex; providers match their recordings | Fixtures; real servers on the harness | `make contract-plex`, `make contract-providers` |

## The fakes

- **fakeplex** (`internal/fakeplex`, `cmd/fakeplex`) serves plex.tv and a Plex
  server from `testdata/fakeplex`, implements every call the Plex client
  makes, records every write, and can fail on purpose (timeouts after a
  write, 401, 503). `fakeplex.Generate` makes libraries of any size.
- **fakellm** (`internal/fakellm`, `cmd/fakellm`) speaks the OpenAI and Ollama
  APIs. Chat follows a per-test script in `testdata/fakellm`; embeddings are
  deterministic.
- **Demo mode** (`mithrandir --demo`) runs the whole app on the fakes. The
  browser tests use it. The public demo (`--public-demo`) is tested in
  `internal/app` (seeding, hourly reset) and `internal/httpapi` (what it
  refuses).
- When a real chat goes wrong, save it as a fakellm script and add it as a
  regression test.
- **Provider recordings** (`testdata/providers`) stand in for each hosted
  model API. With a key set (such as `MITHRANDIR_CONTRACT_ANTHROPIC_KEY`)
  `make contract-providers` calls the live API instead, and with
  `MITHRANDIR_CONTRACT_RECORD=1` it rewrites the recordings, never with
  headers or keys.

## Writing tests

- Required tests talk only to the fakes: never a real Plex or a real model.
- Test at the lowest layer that proves the behaviour; a browser test is only
  for a user journey.
- No wall-clock sleeps: inject the clock, IDs and randomness, and drain the
  job queue on demand.
- Never skip, delete or weaken a test to get green. Fix the code, or stop and
  ask.
- A bug the tests missed gets a regression test and a proposal naming its
  class, why the tests missed it and the layer above that would catch the
  whole class ("When a bug got past the tests" in `AGENTS.md`).
- Go tests are table-driven and run with `-race`. Store tests copy a database
  migrated once (`openTest`, or `storetest.Open` elsewhere) and run with
  `t.Parallel()`; never migrate per test. Size a batch with a field the test
  can shrink, not thousands of rows.
- Browser tests live in `web/e2e`. Each spec starts its own binary with a fresh
  database and the real API. Find elements by role and name, never by class.
  Before moving on, wait for what an action shows when it is done (a
  Connected badge, a closed step). Import `test` and `expect` from
  `web/e2e/fixtures.ts`, which fails a test on any Content Security Policy
  violation and prints each open page's accessibility tree when a test fails. In a cloud container run
  `PLAYWRIGHT_CHROMIUM_PATH=/opt/pw-browsers/chromium make e2e`.
- A new page joins `journey.spec.ts`, which also runs at 390px.

### Coverage

`make coverage` counts code reached from any package's tests, and fails
unless 90% of the statement lines a change adds or edits in product code
run in a test, and product coverage stays at `COVERAGE_FLOOR` in the Makefile
(90%). Moved code is not counted as added. Raise the floor as coverage grows;
never lower it to get a change through. Product code is `cmd/mithrandir` and
`internal/...` without the fakes, tools, test helpers and generated code.

Error paths are covered by store-failure walks: `storetest.BreakTable`
breaks each table in turn under every API operation and every kind of job. A
failure must reach the browser as a bare 500 and end a job with a recorded
reason, never a panic. These carry `//go:build !race`, so `make coverage`
runs them and `make test` does not.

### Performance budgets

`TestReadsStayInTheirQueryBudget` calls every read the API serves and counts
its store statements against `testdata/budgets/queries.json`. More is a
regression; fewer means the budget comes down. The count must not grow with a
library twice the size, which catches a query per film. A new route needs a
budget; `make budgets` rewrites the file. Real timings are the load test's job.

### Tests that guard the design

- Every API operation has a row in `accessRules` (public, signed in, admin)
  and is checked against it (`internal/httpapi/access_rules_test.go`).
- Only `internal/ai` imports Genkit, pinned tools stay pinned, and the app
  builds as a static binary, so no dependency can make it need a libc the
  image does not have (`internal/buildtools`).
- Shared item details are read through the tenant's own items, and every
  item query uses an index (`internal/store`).
- Theme colours keep their contrast in both palettes and every linked brand
  icon ships (`web/src/app.css.test.ts`).
- Generated code matches its source (`make gen-check`). CI regenerates
  `THIRD_PARTY_NOTICES` when `go.mod`, `go.sum`, `web/package.json`,
  `web/pnpm-lock.yaml` or the Go source of `internal/buildtools/cmd/notices`
  changes. Direct edits to the notices also trigger this check.
  Changes to the generator's tests alone skip regeneration.
  For Go app source changes that skip regeneration, `make notice-modules-check`
  compares the modules imported across all release platforms with the
  committed notices. If CI cannot determine the diff, it runs full generation.

### Security checks

- **gosec** in `make lint`. Keep a finding only with
  `//nolint:gosec // <rule>: <why it is safe>`.
- **gitleaks** (`make secrets`) over every commit behind the checked-out one.
- **govulncheck** and **pnpm audit** (`make web-audit`) for known
  vulnerabilities.
- **Grype** (`make image-scan`, main only) fails on a fixable high or critical
  vulnerability in the image. Trivy is not used: its releases were
  compromised in March 2026.

## Real Plex and the test harness

```mermaid
flowchart LR
    CI[GitHub Actions] -- "make harness SUITE=…<br/>uploads the tree, streams the log" --> T
    Dev[A laptop] -- same command --> T
    subgraph R [Railway: only mithrandirtest is public]
        T["mithrandirtest<br/>needs HARNESS_KEY"]
        T --> MT["real-mode Mithrandir<br/>started for this run"]
        T --> P[(plex-test)]
        T --> O[(ollama-test)]
        MT --> P
        MT --> O
    end
```

`make harness` needs only `HARNESS_URL` and `HARNESS_KEY`; the test tokens
stay on Railway. The run service takes one suite at a time. While it is busy
it answers 409 and the caller waits its turn (up to `HARNESS_WAIT`, 45
minutes). Each pull request has its own queue in `railway-test-harness.yml`: a newer push
replaces its waiting run, and a running suite always finishes.

| Suite | Proves | Runs on a pull request that changes | Time |
| --- | --- | --- | --- |
| `plex` | Health, seed, then the Plex contract suite with real reads and writes | Plex code, the seed, the harness | about 1 min |
| `model` | Small Ollama models (`qwen3:1.7b`, `embeddinggemma`, `qwen3-embedding:0.6b`): chat, tools, streaming, embeddings | `internal/ai`, the harness | about 2.5 min |
| `plex-journey` | The owner's whole journey in a browser with nothing fake: sign in, connect, sync, categorize, add a collection to Plex, chat | its spec, the harness | 2 to 5 min |
| `perf` | The load test at 50,000 films (`PERF_SIZES`), fake embedder and model, on the same machine every night | never: nightly and by hand | about 8 min |

`railway-test-harness.yml` compares each `perf` phase and each probe's p95
with the median of up to 14 earlier nights (`internal/loadtest/cmd/perfcheck`).
A night fails when the same phase or probe is more than 15% slower, and past a
floor of 5 seconds for a phase or 200 ms for a probe, for the third night in a
row. One night is not enough: with some 40 timings on a shared machine, a rule
that failed any one of them on one night failed most nights with nothing wrong
(#694). A real slowdown stays, so it is reported on its third night; judging
starts once there are 5 nights before those 3. A p95 of fewer than 20 samples
is left out, unless the calls mostly took longer than the probe's beat: then
the endpoint is why there are few. The probe floor hides a small slowdown of a
fast endpoint; the query budgets above catch most of those on the pull
request.

The history is an artifact named `perf-history` that each run passes on to the
next, kept 30 days. `perfcheck`'s test replays 13 real nights
(`testdata/nights.json`): they must pass, and must fail with a slowdown added.
Change the rule against that test, not by eye. Railway's run service is several
times slower than a laptop, so compare its numbers only with its own. Its
machines are shared, so each run also times a fixed hashing job before the app
starts and after it stops. When that ran more than 15% slower than the median
of earlier runs, the machine was busy: the night is reported but not judged,
and its timings stay out of later medians.

- The plex.tv accounts are throwaway and own nothing but the test server.
- Write tests name what they create `mithrandir-test-<run id>-…` and delete
  it; the seed removes leftovers older than a day.
- Mithrandir reaches Plex as it would in a home, through the connections
  plex.tv lists. The journey approves the plex.tv PIN as Plex Web with the
  test owner's token; sign-in has no test-only path.
- Every suite but `perf` runs with coverage on (`go test -coverpkg=./...`,
  or a binary built with `-cover` for the journey) and counts it against all
  product code. The run's summary page shows each suite's coverage per
  package as a notice, and the log keeps the blocks that ran in a folded
  group, so a report can find what only real Plex and real models reach.
  `perf` stays uninstrumented: coverage slows what it times.
- Railway's hosts are shared, and on a busy one the small model can run at
  a quarter of its usual speed. Before the journey, the harness times a
  short reply. Under 8 tokens a second (`OLLAMA_MIN_TOKENS_PER_SEC`), it
  measures twice more a minute apart, then stops before the journey starts.
  The host can also slow down midway, so when the journey fails it times one
  more reply. Either way, if the host was too slow, `scripts/harness.sh` sends
  the suite again 5 minutes later, for as long as `HARNESS_WAIT` allows. Any
  other failure is final. In the end it fails with an error that names the host
  instead of a timeout deep in the journey. The models run on
  4 threads (`OLLAMA_NUM_THREAD`), half of Ollama's 8 vCPUs, which is about
  twice as fast on a busy host as all 8.
- Railway ends a stream after 15 minutes, so a suite must fit in that. Next:
  the live `providers` contracts.

The runbook for the servers is in `docs/factory.md`.

## Load test

`make loadtest` times sync, indexing, categorizing and API latency against
generated libraries, with memory and disk use. It is never part of required
CI: the `perf` harness suite runs it at 50,000 films nightly, and any other
size runs by hand. 200,000 films takes most of an hour.

```sh
make loadtest                          # 5,000 films, fake embedder
make loadtest SIZES=5k,50k,200k        # several sizes, one report
make loadtest SIZES=20k+3k             # 20,000 films and 3,000 TV shows
make loadtest SIZES=50k EMBED=builtin  # index with the real builtin model
make loadtest SIZES=200k USERS=2       # then a second user of the same server
```

Every run starts with 20,000 finished jobs in the first user's history
(`-jobs`), as on an instance in use for months. Job history is never deleted,
so a read that slows with it looks fast on a fresh database. Seed anything
else that only grows the same way.

The report goes to `bin/loadtest/<time>/report.md`. Compare runs on the same
machine.
