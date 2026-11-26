# 0012. Default embedding model, chosen with an eval set

Date: 2026-11-26. Status: accepted; the benchmark result is pending a run on
real hardware.

## Context

The spec leaves the default embedding model open between
`qwen3-embedding:0.6b` and `embeddinggemma`, to be picked by benchmark on
Mithrandir's own search queries, with `embeddinggemma` as the hard default.
Tests never call a real model (AGENTS.md), and the cloud sessions that build
Mithrandir cannot reach `ollama.com` to pull one, so the benchmark has to run
by hand where Ollama runs: Mike's machine or the homelab runner.

## Decision

- The eval set lives in `testdata/evals/embeddings/`: `library.json`, 42
  well-known films with short summaries in the fakeplex fixture format, and
  `queries.json`, 30 search queries naming the films each should find. The
  queries mix plot descriptions ("a creature stalks a spaceship crew"), moods
  and genres ("screwball romantic comedy") and people ("movies directed by
  Fritz Lang"), the kinds of things people ask `search_library` for.
- `make eval-embeddings` runs `internal/index/cmd/embedeval` against a local
  Ollama (`OLLAMA_URL`, default `http://localhost:11434`) for each model in
  `EMBED_MODELS` (default both candidates). It embeds the documents with
  `index.Document` and the queries as typed, ranks with the same cosine scan
  as `search_library`, and prints recall@10, the time to embed the library and
  the mean time per query, then the queries each model missed. It never pulls
  a model: run `ollama pull <model>` first. It is not part of `make check` or
  CI.
- The metric decides: the model with the higher mean recall@10 is the
  default. Within 0.03 of each other, `embeddinggemma` wins because it is the
  smaller model (about 300M parameters and 768 dimensions against 600M and
  1,024), which embeds a library faster on a CPU and stores smaller vectors.
- Until the run below is recorded, the default stays `embeddinggemma`, the
  spec's hard default. The model settings page suggests it for the Embed
  role (`suggestedEmbedModel` in `web/src/lib/components/models/settings.svelte.ts`).

## Result

Not run yet. Record the table `make eval-embeddings` prints here, with the
date, the Ollama version and the hardware, and change the suggested model if
the rule above picks `qwen3-embedding:0.6b`.

| Model | Recall@10 | Index time | Mean query time |
| --- | --- | --- | --- |
| `qwen3-embedding:0.6b` | | | |
| `embeddinggemma` | | | |

## Consequences

The default can be re-checked whenever a new candidate appears by adding it to
`EMBED_MODELS`. The eval sends documents and queries without the task prefixes
both model cards recommend, because `search_library` sends none; trying
prefixes is a separate change to indexing and search that this eval can then
measure. Changing the suggested model never changes an instance's picked
model; an admin who switches re-embeds through the fingerprint as before.
