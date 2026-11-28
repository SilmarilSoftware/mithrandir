# Real-model test environment on Railway

Status: **Draft** for Mike's review (2026-11-28). Nothing here is built yet.
Once Mike accepts it, the build issues listed at the end get filed.

Today every automated AI check runs against fakellm or against recorded
provider replies. Nothing proves that Mithrandir works end to end with a
real model, least of all a small self-hosted one, which M3 made a hard
requirement ("must work on small self-hosted models"). Backlog #192 (run the
embedding eval on real Ollama) has waited since M4 because cloud sessions
cannot pull Ollama models, and the nightly `ai-eval` job waits for a homelab
GPU runner that does not exist yet.

This document designs a small Ollama server on Railway with a few pinned
open models, and a GitHub workflow that runs a basic real-model suite against
it, with no person involved after the one-time setup. It sits next to the
real-Plex test server (docs/specs/real-plex-test-env.md) and copies its
choices where they fit.

## Decisions

1. **An `ollama-test` service in the existing `mithrandir` Railway project.**
   Same reasoning as `plex-test`: Railway is only for testing. It gets watch
   paths of `deploy/ollama-test/**` only, so Focused PR Environments leave it
   out of other PRs' deploys, as they already do for `plex-test`.
2. **Models are pulled on boot from a variable and kept on a volume.**
   Railway has no Ollama-specific hosting: its Ollama templates all run the
   stock `ollama/ollama` image with a volume at `/root/.ollama` and leave
   pulling to the user, and Ollama itself has no setting that pulls models on
   start. So `deploy/ollama-test/` is a thin image: `ollama/ollama` pinned by
   tag and digest, plus Caddy (decision 4) and a short entrypoint. The
   entrypoint starts `ollama serve`, then pulls each model named in the
   Railway variable `OLLAMA_TEST_MODELS` (for example
   `qwen3:1.7b,embeddinggemma,qwen3-embedding:0.6b`) that `ollama list` does
   not already show, and only then opens the public port, so the health
   check passes once every model is there. A 5 GB volume at `/root/.ollama`
   keeps the weights, so models download once, not on every deploy or wake.
   Changing the model list is a variable change and a redeploy, with no
   image rebuild. Ollama tags can move, so the workflow writes each model's
   digest from `/api/tags` to the job summary, and a nightly run whose
   digests differ from the ones pinned in the workflow says so in the drift
   issue. Refreshing a model on purpose means deleting it on the server
   (`ollama rm`) and updating the pin.
3. **Models (all small enough for CPU):**

   | Role in the tests | Model | Licence | Size (Q4) | Why |
   | --- | --- | --- | --- | --- |
   | Chat and categorize | `qwen3:1.7b` | Apache 2.0 | about 1.4 GB | Supports tool calls and JSON output in Ollama, which chat (the `search_library` tool) and categorize (structured proposals) both need; 32k context |
   | Embeddings | `embeddinggemma` | Gemma terms | about 0.6 GB | The model Mithrandir suggests for Ollama today (ADR 0012) |
   | Embeddings | `qwen3-embedding:0.6b` | Apache 2.0 | about 0.6 GB | The other candidate in ADR 0012's rule; together they finish #192 |

   *Gemma for chat was considered:* `gemma3:1b` does not support tool calls
   in Ollama, so the chat tool loop could not be tested with it. Gemma's
   terms are fine for a test server; nothing here ships. `qwen3:0.6b` was
   also considered: it is faster, but at that size structured output fails
   often enough to make the suite flaky. *Mike decides*; the table is the
   recommendation.
4. **A bearer token in front of Ollama.** Ollama has no authentication, and a
   public Railway domain would let anyone use the server. The image runs a
   small reverse proxy (Caddy) on the public port that requires
   `Authorization: Bearer $OLLAMA_TEST_TOKEN` and forwards to Ollama on
   localhost. Mithrandir's Ollama provider already sends its API key as a
   bearer token (`internal/ai/ollama.go`), so the tests configure the
   provider exactly as a user behind a proxy would. The token is a Railway
   variable and a GitHub environment secret.
5. **Serverless (sleeps when idle).** Unlike Plex, Ollama needs no presence
   anywhere, so the service uses Railway's Serverless setting: it sleeps
   after 10 minutes without traffic and wakes on the next request. The
   workflow's first step polls `/api/tags` until the server answers (cold
   start plus first model load, under a minute expected). This keeps the
   cost to the minutes the suite runs (see Cost).
6. **Mithrandir runs inside the GitHub job, against fakeplex.** As in
   `make e2e`, the job starts the built binary, here with the Ollama server
   as its provider for chat, categorize and embed. The Plex side stays
   fakeplex with a fixture library, so a real-model failure is never a Plex
   failure. The real-Plex journey (#278) already covers real Plex.
7. **When it runs: nightly, on demand, and on pull requests that touch the AI
   code, never as a required check.** A new workflow `model-real.yml`
   (`environment: model-test`, `concurrency: model-test`) runs nightly, by
   hand, and on PRs that change `internal/ai/`, `internal/categorize/`,
   `internal/candidates/`, `internal/chat/`, `internal/index/`,
   `deploy/ollama-test/` or the workflow itself. As with the Plex workflow,
   an outside server going down must not block a merge, and a nightly
   failure opens or updates one drift issue.

## What the suite checks

The tests assert structure and limits, not wording. A small model's answers
vary, so a check that compares text would be flaky by design.

1. **Provider contract, live.** A new `TestContractOllama` runs the same
   contract cases as the cloud providers against the real server: list
   models, a plain chat turn, a tool call round trip, a structured (JSON
   schema) reply, and an embedding with the expected dimensions. Without
   `MITHRANDIR_CONTRACT_OLLAMA_URL` it replays recordings, like the others.
2. **Categorize on a small model.** Start Mithrandir against fakeplex
   (`testdata/fakeplex/small.json` or a slightly larger fixture), pick
   `qwen3:1.7b` with a 4k context window (the "basic" card tier from #92),
   sync, and run auto-categorization. Pass when the job finishes without an
   error, every proposal names only films that exist in the library, no
   request exceeded the context budget (from the usage log), and at least
   one proposal was made.
3. **Chat with the library.** Ask a fixed question ("which silent comedies
   do I have?"). Pass when the reply is non-empty, the model called
   `search_library` at least once, every film the reply links exists in the
   library, and the turn stayed within its token budget.
4. **Semantic index and search.** Pick each embedding model in turn, build
   the index, and run a search. Pass when every item is embedded with the
   model's dimensions and the search returns results.
5. **The embedding eval (#192).** Run `make eval-embeddings` with
   `EMBED_MODELS=embeddinggemma,qwen3-embedding:0.6b` and write the table to
   the job summary. It reports and never fails. The first green run's table
   goes into ADR 0012, which closes #192.

Timings on the tiny libraries are expected in minutes: `qwen3:1.7b` on 4
vCPUs generates roughly 15 to 25 tokens a second, and categorize on the
small fixture is a handful of calls. The issues measure the real numbers.

## Cost (estimate)

Railway bills $20 per vCPU-month and $10 per GB-month of RAM, per second of
use, and nothing while a serverless service sleeps.

- Volume: 5 GB at $0.15 per GB-month, about $0.75 a month, billed whether
  the service sleeps or not.
- Size: up to 4 vCPU and 3 GB RAM (Ollama keeps one model loaded at a time,
  `OLLAMA_MAX_LOADED_MODELS=1`).
- Nightly plus a few PR runs, about 20 minutes awake a day: roughly 10 hours
  a month, which is about $1 of CPU and $0.50 of RAM at full use, plus the
  volume. Expect **$2 to $4 a month**, measured after the first week.
- If Serverless turned out not to work for it, always on would cost about
  $30 to $50 a month at idle-to-light use, so the first build issue checks
  sleep and wake explicitly.

## What Mike does by hand

1. Approve this design.
2. After the service exists: add `OLLAMA_TEST_TOKEN` to the GitHub
   `model-test` environment (Claude sets the same value on Railway and tells
   Mike where to copy it from), the same way as `PLEX_TEST_OWNER_TOKEN`.
3. Review the workflow PR (`.github/` is a protected path).

## Build issues to file after approval

1. **`ollama-test` service:** `deploy/ollama-test/` (Dockerfile with the pinned
   Ollama image, Caddy bearer proxy, pull-on-boot entrypoint),
   `.railway/railway.ts` entry with the volume, watch paths and Serverless, runbook in docs/factory.md. Checks:
   sleep and wake with the volume attached, cold-start time, a second boot
   pulls nothing, the proxy refuses a missing or wrong
   token.
2. **`TestContractOllama`:** the live and recorded Ollama contract suite
   (decision-free, can start in parallel with 1).
3. **Real-model suite:** the categorize, chat and index checks above as a
   Go test package driven by `MITHRANDIR_REAL_MODEL_URL`, plus a
   `make test-model-real` target.
4. **`model-real.yml` workflow** (needs-human, `.github/`): health and wake
   step, contract suite, real-model suite, embedding eval to the job
   summary, drift issue on nightly failure.
5. **Record the eval in ADR 0012** from the first green run, and change the
   suggested Embed model if the rule says so (closes #192).
