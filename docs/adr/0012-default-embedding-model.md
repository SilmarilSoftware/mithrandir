# 0012. Default embedding model, chosen with an eval set

Date: 2026-11-26, eval set grown 2026-11-27, builtin default 2026-11-28.
Status: accepted; the Ollama benchmark result is pending a run on real
hardware.

## Context

The spec leaves the default embedding model open between
`qwen3-embedding:0.6b` and `embeddinggemma`, to be picked by benchmark on
Mithrandir's own search queries, with `embeddinggemma` as the hard default.
Tests never call a real model (AGENTS.md), and the cloud sessions that build
Mithrandir cannot reach `ollama.com` to pull one, so the benchmark has to run
by hand where Ollama runs: Mike's machine or the homelab runner.

## Decision

- The eval set lives in `testdata/evals/embeddings/`: `library.json`, 506
  well-known films with short summaries in the fakeplex fixture format, and
  `queries.json`, 60 search queries naming the films each should find. The
  queries mix plot descriptions ("a creature stalks a spaceship crew"), moods
  and genres ("screwball romantic comedy") and people ("movies directed by
  Fritz Lang"), the kinds of things people ask `search_library` for.
- The set started with 42 films and the first 30 queries, and every model
  scored near 1 on it, so it could not tell a good model from a great one.
  Issue #222 grew it: most added films are look-alikes of a wanted one (same
  director, genre, decade or franchise, such as *Nosferatu the Vampyre* next
  to *Nosferatu*, or bleak boxing films next to underdog sports stories), and
  the 30 added queries are harder: plot paraphrases that share few words with
  the summary, moods, people, and titles in their original language
  ("Das Leben der Anderen"). Every film in the library that answers a query
  is in its want list, and no query wants more than 10, so a perfect model
  scores 1. Adding a film means checking it against every query.
- `make eval-embeddings` runs `internal/index/cmd/embedeval` for each
  candidate in `EMBED_MODELS`. The default is `builtin`, the in-process model
  of ADR 0015, so the eval runs anywhere with no Ollama (`make model` fetches
  its files first). Any other name is an embedding model on a local Ollama
  (`OLLAMA_URL`, default `http://localhost:11434`), for example
  `EMBED_MODELS=builtin,qwen3-embedding:0.6b,embeddinggemma`. It embeds the
  documents with `index.Document` and the queries as typed, ranks with the
  same cosine scan as `search_library`, and prints recall@10, documents
  embedded per second, the time to embed the library and the mean time per
  query, then the queries each model missed. It never pulls a model: run
  `ollama pull <model>` first. It is not part of `make check` or CI.
- The metric decides: the model with the higher mean recall@10 is the
  default. Within 0.03 of each other, `embeddinggemma` wins because it is the
  smaller model (about 300M parameters and 768 dimensions against 600M and
  1,024), which embeds a library faster on a CPU and stores smaller vectors.
- Until the run below is recorded, `embeddinggemma` is the model suggested
  on Ollama. The model settings page suggests it for the Embed role on an
  Ollama or OpenAI-compatible host (`suggestedEmbedModel` in
  `web/src/lib/components/models/settings.svelte.ts`).
- **The instance default is the builtin model (2026-11-28, issue #221).**
  Mike decided on 2026-11-26 that the in-process builtin model of ADR 0015
  is the default (since 2026-11-28 `granite-embedding-small-english-r2`), so
  a new instance builds its index with no model server. While no Embed model
  is picked and the model's files are installed, startup adds a `builtin`
  provider, "Built-in (Granite small r2)", or reuses one, and picks it for
  Embed
  (`seedBuiltinEmbed` in `internal/app`). It never changes a picked Embed
  model, so an instance already on Ollama stays there; demo mode keeps its
  fake model; without the files Embed stays unpicked, as before. The rule
  above now only picks which Ollama model to suggest to an admin who wants
  a larger model than the builtin one.

## Result

Record the table `make eval-embeddings` prints here, with the date, the
Ollama version and the hardware, and change the suggested model if the rule
above picks `qwen3-embedding:0.6b`. The Ollama candidates have not been run
yet.

| Model | Recall@10 | Docs/s | Index time | Mean query time |
| --- | --- | --- | --- | --- |
| `qwen3-embedding:0.6b` | | | | |
| `embeddinggemma` | | | | |
| `builtin` (all-MiniLM-L6-v2), `GOEXPERIMENT=simd` | 0.641 | 77.8 | 6.5s | 20ms |
| `builtin` (all-MiniLM-L6-v2), no SIMD | 0.641 | 13.7 | 37.0s | 20ms |
| `builtin` (granite-embedding-small-english-r2), `GOEXPERIMENT=simd` | 0.733 | 56.0 | 9.0s | 44ms |

The granite row was run on 2026-11-28 on the same box; it replaced
all-MiniLM-L6-v2 as the builtin model (ADR 0015). The MiniLM rows were run on 2026-11-27 on a 4-vCPU Intel Xeon cloud box
at 2.30 GHz (Go 1.27.4, linux/amd64) with 506 films and 60 queries. The
model scores 0.675 on the 30 original queries and 0.606 on the 30 harder
ones; on the original 42-film set it scored 0.983. It misses most
original-language titles, which it was never trained on, and broad mood and
genre queries such as "screwball romantic comedy", where the look-alikes
crowd out the wanted films.

## Consequences

The default can be re-checked whenever a new candidate appears by adding it to
`EMBED_MODELS`. The eval sends documents and queries without the task prefixes
both model cards recommend, because `search_library` sends none; trying
prefixes is a separate change to indexing and search that this eval can then
measure. Changing the suggested model, or the default, never changes an
instance's picked model; an admin who switches re-embeds through the
fingerprint as before. The builtin model scores lower on the harder
queries than a larger Ollama model may; the Ollama rows above will show by
how much, and an admin can switch at any time.
