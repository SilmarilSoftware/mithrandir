# Testing

**Every pull request proves itself.** It shows that the change works, stays
fast and stays secure, with the evidence on the pull request instead of a
reviewer's trust. Required CI uses only things we own, so it is quick and never
flaky because of someone else's server. Real Plex and real models are tested
too, on a private test harness that never blocks a merge.

The design is in [architecture.md](architecture.md). Commands are in
`AGENTS.md`.

## Principles

1. **Fakes on the merge path, real servers beside it.** Required tests talk only
   to `fakeplex` and `fakellm`. Real Plex and real models run on the harness,
   which reports drift but never blocks a merge.
2. **Test at the lowest layer that proves the behaviour.** A browser test is
   only for a user journey.
3. **No luck.** No wall-clock sleeps: inject the clock, IDs and randomness, and
   drain the job queue on demand. Performance checks count queries instead of
   timing them.
4. **Never skip, delete or weaken a test to get green.** Fix the code, or stop
   and ask.
5. **Show the proof.** Every pull request gets one evidence comment with each
   check's result, time and coverage. A ci job adds its own proof by uploading
   a short Markdown file as an `evidence-<name>` artifact.

## What every pull request proves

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
    PR --> R[AI review against the rules]
    W & F & S --> E([Evidence comment])
    E & R --> M([Merge])
```

A pull request runs only the jobs its files touch (the `changes` job), and
should finish in about ten minutes. Required checks: lint, generated, go-test,
coverage, migrations, image, e2e, provider-contract, security, ai-review.
`image` runs on main pushes only, and a skipped job counts as passing.

## The layers

```mermaid
flowchart LR
    U["Unit and store<br/>Go, real SQLite"] --> A["API and workflow<br/>in-process, fakes"] --> B["Browser<br/>Playwright, demo mode"] --> H["Real servers<br/>harness, load test"]
    many([many, fast, every PR]) -.- U
    H -.- few([few, slow, never block a merge])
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

## When things run

```mermaid
flowchart LR
    subgraph P [Every pull request]
        p1[Required CI]
        p2[Harness suites its files touch]
    end
    subgraph M [Every push to main]
        m1[Required CI]
        m2[Image build, smoke, Grype scan]
        m3[Release dry run]
    end
    subgraph N [Nightly]
        n1[Every harness suite]
    end
    subgraph H [By hand]
        h1[Load test]
        h2[Live provider contracts]
        h3[Embedding eval]
    end
    P --> M --> N --> H
```

A failed nightly harness run opens or updates one issue.

## The fakes

- **fakeplex** (`internal/fakeplex`, `cmd/fakeplex`) serves plex.tv and a Plex
  server from `testdata/fakeplex`, implements every call the Plex client
  makes, records every write, and can fail on purpose (timeouts after a
  write, 401, 503). `fakeplex.Generate` makes libraries of any size.
- **fakellm** (`internal/fakellm`, `cmd/fakellm`) speaks the OpenAI and Ollama
  APIs. Chat follows a per-test script in `testdata/fakellm`; embeddings are
  deterministic.
- **Demo mode** (`mithrandir --demo`) runs the whole app on the fakes. The
  browser tests use it.
- When a real chat goes wrong, save it as a fakellm script and add it as a
  regression test.
- **Provider recordings** (`testdata/providers`) stand in for each hosted
  model API. With a key set (such as `MITHRANDIR_CONTRACT_ANTHROPIC_KEY`)
  `make contract-providers` calls the live API instead, and with
  `MITHRANDIR_CONTRACT_RECORD=1` it rewrites the recordings, never with
  headers or keys.

## Writing tests

- Go tests are table-driven and run with `-race`. Store tests copy a database
  migrated once (`openTest`, or `storetest.Open` elsewhere) and run with
  `t.Parallel()`; never migrate per test. Size a batch with a field the test
  can shrink, not thousands of rows.
- Browser tests live in `web/e2e`. Each spec starts its own binary with a fresh
  database and the real API. Find elements by role and name, never by class.
  Before moving on, wait for what an action shows when it is done (a
  Connected badge, a closed step). Import `test` and `expect` from
  `web/e2e/fixtures.ts`, which prints each open page's accessibility tree when
  a test fails. In a cloud container run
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
- Only `internal/ai` imports Genkit, and pinned tools stay pinned
  (`internal/buildtools`).
- Shared item details are read through the tenant's own items, and every
  item query uses an index (`internal/store`).
- Theme colours keep their contrast in both palettes and every linked brand
  icon ships (`web/src/app.css.test.ts`).
- Generated code matches its source (`make gen-check`).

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
minutes). Each pull request has its own queue in `harness.yml`: a newer push
replaces its waiting run, and a running suite always finishes.

| Suite | Proves | Runs on a pull request that changes | Time |
| --- | --- | --- | --- |
| `plex` | Health, seed, then the Plex contract suite with real reads and writes | Plex code, the seed, the harness | about 1 min |
| `model` | Small Ollama models (`qwen3:1.7b`, `embeddinggemma`, `qwen3-embedding:0.6b`): chat, tools, streaming, embeddings | `internal/ai`, the harness | about 2.5 min |
| `plex-journey` | The owner's whole journey in a browser with nothing fake: sign in, connect, sync, categorize, add a collection to Plex, chat | its spec, the harness | 2 to 5 min |

- The plex.tv accounts are throwaway and own nothing but the test server.
- Write tests name what they create `mithrandir-test-<run id>-…` and delete
  it; the seed removes leftovers older than a day.
- Mithrandir reaches Plex as it would in a home, through the connections
  plex.tv lists. The journey approves the plex.tv PIN as Plex Web with the
  test owner's token; sign-in has no test-only path.
- Railway ends a stream after 15 minutes, so a suite must fit in that. Next:
  `perf` (log kept on the service, caller polls) and live `providers`.

The runbook for the servers is in `docs/factory.md`.

## Load test

`make loadtest` times sync, indexing, categorizing and API latency against
generated libraries, with memory and disk use. It is a manual step, never CI;
200,000 films takes most of an hour.

```sh
make loadtest                          # 5,000 films, fake embedder
make loadtest SIZES=5k,50k,200k        # several sizes, one report
make loadtest SIZES=20k+3k             # 20,000 films and 3,000 TV shows
make loadtest SIZES=50k EMBED=builtin  # index with the real builtin model
make loadtest SIZES=200k USERS=2       # then a second user of the same server
```

The report goes to `bin/loadtest/<time>/report.md`. Compare runs on the same
machine.
