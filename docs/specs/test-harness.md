# Test harness on Railway

Status: **Draft** for Mike's review (2026-12-02). Nothing here is built yet.
It replaces the earlier real-model design in this pull request (#305), which
added a second, separate stack. Mike asked on 2026-11-29 to redesign the
Railway test setup so it is easier to run, and gave the shape: one public
`mithrandirtest` service that GitHub CI reaches with an API key, with
Mithrandir, Plex and Ollama on Railway's private network, and Mithrandir
perhaps public so he can try it by hand. The proposal discussed with him is
the Claude doc "Test harness redesign (proposal)".

Once Mike accepts this, the build issues at the end get filed, and
docs/specs/real-plex-test-env.md keeps only what is still true of the Plex
server itself (image, seed library, accounts).

## Why change what works

The real-Plex checks have been green since PR #306 (2026-11-28). What hurts is
running and keeping them:

1. **No one-command run.** A full run by hand is four commands
   (`scripts/plex-test-health.sh`, `go run ./cmd/plexseed`,
   `make contract-plex`, `make e2e-plex-real`), with the same token under two
   names (`PLEX_TEST_OWNER_TOKEN`, `MITHRANDIR_CONTRACT_PLEX_TOKEN`).
2. **Slow loop when changing a test.** Every change is push, dispatch, wait 5
   to 7 minutes. Building the browser journey (#278) took 8 dispatched runs.
   Cloud sessions cannot reach plex.tv, so agents can only iterate through CI.
3. **Config in three places.** `.railway/railway.ts`, the Railway dashboard
   (domain, watch paths, Focused PR Environments, `PLEX_CLAIM`) and the
   GitHub environment `mithrandir / plex-test`.
4. **Recovery needs Mike.** A lost volume means a 4-minute claim window by
   hand; a signed-out token means copying a new one from a browser.
5. **Tangled with the demo.** `plex-test` sits in `production`, the
   environment PR deploys copy, and relies on watch paths to stay out of them.
6. **#305 doubled it.** A second service, token proxy, workflow, GitHub
   environment, token and runbook.
7. **Only Mike can run it.** Once the repository is public, nobody else can
   run a real-server check.

## Decisions

1. **One public way in: `mithrandirtest`.** *Mike's design.* A new small Go
   service, `cmd/mithrandirtest`, is the only harness service with a public
   address. It accepts a test run with `Authorization: Bearer <HARNESS_KEY>`,
   runs it inside Railway, and streams the log back. Everything else is on
   the private network.
2. **Tests run inside Railway, not in GitHub's runner.** A gateway that only
   forwards traffic cannot work for Plex: Mithrandir dials the addresses
   plex.tv advertises, and those requests cannot carry our key. So the caller
   (CI or a laptop) builds a bundle from its working tree and sends it; the
   runner executes it next to the servers. A GitHub self-hosted runner on
   Railway was rejected for the reason in #333: any workflow in a pull request
   could target it.
3. **A separate `harness` Railway environment in the `mithrandir` project.**
   It holds the four harness services. The demo service and its PR previews
   stay in `production`, unchanged, so PR deploys never copy a test server and
   watch-path workarounds go away. Railway lets a service exist in one
   environment only (a service can be deleted from an environment). If that
   turns out to fight PR environments, the fallback is a separate
   `mithrandir-harness` project.
4. **The only secret GitHub and laptops hold is the harness key.** The Plex
   owner token, `PLEX_TEST_SERVER` and any model key live on Railway as
   variables of `mithrandirtest`. The GitHub environment becomes `harness`
   with `HARNESS_URL` and `HARNESS_KEY`; locally the same two go in a
   gitignored `.env.harness`.
5. **The model suite from #305 is a harness suite.** `ollama-test` joins the
   harness on the private network, so it needs no Caddy token proxy, no
   `model-real.yml`, no `model-test` environment and no `OLLAMA_TEST_TOKEN`.
   #305's model choices and assertions carry over unchanged (see "Suites").
6. **Never a required check, and write checks still fail red.** As today, an
   outside server going down must not block a merge, and a real failure of a
   Plex write check fails the job. Nightly failures open one issue per suite.

## Layout

| Service | Public | What it is | Runs |
| --- | --- | --- | --- |
| `mithrandirtest` | Yes, key required | `cmd/mithrandirtest` on a Playwright base image (it needs Chromium for the browser journey). Holds the test tokens | Serverless, sleeps between runs |
| `mithrandir` | Mike's choice (open question 1) | Latest `main` in real mode, not demo, signed in to `plex-test` and set up with `ollama-test`, data on a small volume. Tests never use it | Always on |
| `plex-test` | No | Today's Plex server, moved here, with no public domain | Always on, for its plex.tv presence |
| `ollama-test` | No | Pinned `ollama/ollama` with the models on a 5 GB volume, pulled on boot (from #305) | Serverless |

Services reach each other by name (`plex-test.railway.internal`,
`ollama-test.railway.internal`). Railway environments created after
2025-10-16 resolve those names to private IPv4 and IPv6 addresses.

### Reaching a private Plex

Mithrandir's Plex guard (ADR 0013, `internal/plex/guard.go`) dials a private
address only through a `*.plex.direct` name over TLS, which is how Plex
certifies servers on a home LAN. It must not be loosened for tests. On Railway
today, plex.tv already lists Plex's private address as a local `plex.direct`
connection (real-plex-test-env.md, "Reaching it from GitHub's runners"); from
inside the `harness` environment that connection is reachable, so Mithrandir
takes the same path a typical home user does, which today's setup never
tests. The spike (build step 1) confirms it. If it fails, `plex-test` keeps a
public domain and `ADVERTISE_IP` as now; Plex already requires a token for
everything except `/identity`.

With no public address, app.plex.tv can no longer reach the server; Mike looks
at it through the public `mithrandir` instead.

### Recovery without Mike

- **Self-claiming Plex.** A new environment means a new `/config` volume, so
  `deploy/plex-test/` gets an entrypoint that, when the server is unclaimed,
  asks plex.tv for a claim token with the owner token
  (`GET https://plex.tv/api/claim/token.json`) and claims it, then sets the
  friendly name `mithrandir-test`. A lost volume heals on the next deploy.
- **`make harness-login`** gets a new owner token through a plex.tv PIN from
  the terminal (open the link, approve, done) and prints the value to put on
  Railway. No more copying from a browser's localStorage.

## How a run works

The same command runs from a laptop and from CI, and both see the same log and
the same result.

1. `make harness SUITE=plex` (or `plex-journey`, `model`, `all`) builds a
   bundle from the working tree, including changes not yet pushed: the
   `mithrandir`, `fakellm` and `plexseed` binaries for linux/amd64, the Plex
   contract tests and the model suite compiled with `go test -c`, and the
   Playwright tests with their packages.
2. It posts the bundle and the suite names to `$HARNESS_URL/runs` with the
   key. The first request wakes the service.
3. `mithrandirtest` runs one run at a time (replacing today's
   `concurrency: plex-test` group) and queues the rest. It unpacks the bundle
   into a scratch folder and runs it as an unprivileged user with the private
   addresses and test tokens in its environment: preflight (servers answer,
   tokens valid, models present), seed, then each suite. Each suite that needs
   Mithrandir starts its own from the bundle, with a fresh database.
4. The log streams back (server-sent events or chunked text), passed through
   the contract suite's token redactor. The command exits with the run's
   result. Results and failure screenshots stay on the service for 7 days at
   `$HARNESS_URL/runs/<id>`.

`harness.yml` replaces `plex-real.yml`: changed paths pick the suites (the
Plex paths from `plex-real.yml` for `plex`; the AI paths from #305 for
`model`), "Run workflow" has a suite dropdown, a `harness:full` label runs
everything on a pull request, and the nightly runs `all`. Fork pull requests
never get the `harness` environment.

## Suites

| Suite | What it runs | When |
| --- | --- | --- |
| `plex` | Health and seed, then `TestContract*` in `internal/plex` with disposable writes | Nightly, on demand, PRs touching Plex code |
| `plex-journey` | The owner's browser journey (`web/e2e/plex-real.spec.ts`, Plex Web identity for the PIN) | Nightly, on demand |
| `model` | The checks below against `ollama-test`, with fakeplex as the Plex side so a model failure is never a Plex failure | Nightly, on demand, PRs touching AI code |

The `model` suite, from #305:

- **Models.** `qwen3:1.7b` for chat and categorize (tool calls and JSON output
  in Ollama; `gemma3:1b` has no tool calls, `qwen3:0.6b` is too unreliable at
  structured output). `embeddinggemma` and `qwen3-embedding:0.6b` for
  embeddings. Digests are written to the log, and a nightly run whose digests
  differ from the pinned ones says so.
- **Provider contract, live.** `TestContractOllama`: list models, a chat turn,
  a tool call round trip, a JSON-schema reply, an embedding with the expected
  dimensions. It replays recordings when no server is set.
- **Categorize on a small model.** `qwen3:1.7b` at a 4k context window on a
  fakeplex fixture: the job finishes, every proposal names only real films,
  no request exceeds its budget, at least one proposal.
- **Chat.** A fixed question: a non-empty reply, at least one
  `search_library` call, only real films linked, within the turn budget.
- **Semantic index.** Each embedding model builds the index with the right
  dimensions and a search returns results.
- **Embedding eval (#192).** `make eval-embeddings` with both Ollama models;
  reports, never fails. The first table goes into ADR 0012.

The tests assert structure and limits, never wording.

## Security

The key lets whoever holds it run code inside the `harness` environment. That
is its job, so what the runner can reach is kept small:

- It holds only the throwaway test accounts' tokens: no Railway token, no
  GitHub token, nothing of Mike's own.
- The key lives in the GitHub `harness` environment, which fork pull requests
  never get, and in `.env.harness`. Rotating it is one Railway variable and
  one secret.
- Requests without the key get 401 before anything is read; the key is
  compared in constant time; bundles are capped in size.
- The public `mithrandir` uses the normal Plex sign-in, so only accounts with
  access to the test server get in.
- Nothing secret goes in the repository.

## Cost (estimates per month)

| Service | Estimate |
| --- | --- |
| `plex-test`, always on | $1 to $3 (real figure due 2026-12-04, real-plex-test-env.md) |
| `mithrandir`, always on, small volume | $1 to $2 |
| `mithrandirtest`, awake only during runs | under $1 |
| `ollama-test`, serverless, 5 GB volume | $2 to $4 |
| **Total** | **about $5 to $10** |

GitHub minutes stay about the same (the job builds the bundle and waits), and
become free once the repository is public.

## Build steps

In this order, each pull request under about 400 lines:

1. **Spike** on Railway: create the `harness` environment, move a copy of
   `plex-test` into it with no domain, and check that Mithrandir on the
   private network connects through `plex.direct`, that a serverless service
   wakes on private traffic, and that PR environments ignore `harness`.
   Results go into this document.
2. **ADR 0025 and this spec** marked accepted (this pull request).
3. **`cmd/mithrandirtest`:** key check, one-at-a-time queue, bundle unpack,
   streamed log, results. Tested locally against fakeplex and fakellm.
4. **`make harness` and the bundle**, `.env.harness`, `make harness-login`.
5. **The `harness` environment:** `mithrandirtest`, the real-mode
   `mithrandir`, `plex-test` made private, the self-claiming entrypoint,
   `.railway/railway.ts` updated and checked with `railway config plan`.
6. **`harness.yml`** replacing `plex-real.yml`, and the GitHub `harness`
   environment replacing `mithrandir / plex-test` (protected path, Mike
   reviews).
7. **The `model` suite and `ollama-test`:** the service, `TestContractOllama`,
   the suite package, and the ADR 0012 eval (closes #192).

## What Mike does by hand

1. Answer the open questions and approve this design.
2. Put `HARNESS_KEY` in the GitHub `harness` environment (Claude sets the
   same value on Railway and says where to copy it from).
3. Review the workflow pull request (`.github/` is protected).

## Open questions

1. Should the public real-mode `mithrandir` be in (recommended, about $1 to
   $2 a month)? If so, should Mike's own Plex account get a share of the test
   server so he can sign in as himself? That share is most of #273's
   shared-account setup too.
2. May Claude run the spike (build step 1)? It only adds a `harness`
   environment to the `mithrandir` Railway project; `production` is not
   touched.
