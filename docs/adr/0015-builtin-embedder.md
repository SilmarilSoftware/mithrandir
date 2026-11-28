# 0015. A builtin embedder: granite-embedding-small-english-r2 in pure Go, weights fetched and pinned

Date: 2026-11-27, model changed 2026-11-28. Status: accepted.

## Context

Semantic search needs an embedding model, and today that means the admin runs
Ollama (or pays a cloud API) before the index can build. Mike decided on
2026-11-26 to bundle a small model and run it in-process
([research](https://claude.ai/artifact/2jUNVMUjqEG3iyAgg7pPiT)), keeping the
two rules the build already lives by: CGO stays off, and the image stays a
single static binary on distroless. Issue #219 adds the provider; turning it on
by default, build flags and UI are separate issues.

## Decision

- **Provider type `builtin`.** It takes no base URL and no key, serves one
  model, `granite-embedding-small-english-r2` (384 dimensions), and only the
  `embed` role:
  `CanChat` is false, so picking it for `chat` or `categorize` is a 422, and
  its chat model answers `ErrChatUnsupported`. The model list is that one
  name. Migration 0019 widens the `ai_providers.type` check; it rebuilds the
  two tables that reference `ai_providers` as well, because SQLite cannot
  change a CHECK in place and foreign keys stay on inside goose's transaction.
  The index fingerprint already covers provider type, model and dimensions,
  so switching to or from it re-embeds.
- **Runtime: hugot with its Go backend (GoMLX).** hugot loads the ONNX graph
  through onnx-gomlx and runs it on GoMLX's pure-Go `simplego` backend; it
  tokenizes with go-huggingface's tokenizer. The model pools by taking the
  first token's (`[CLS]`) hidden state; hugot only mean-pools, so `Embed`
  takes hugot's raw hidden states and pools and L2-normalizes them itself. Only `internal/ai` imports hugot, GoMLX or
  go-huggingface; the rest of the app sees `ai.Embedder`. The model loads on
  first use, once per process, and runs one batch at a time.
- **We cut long texts ourselves.** hugot does not truncate with its Go
  tokenizer. The model reads up to 8,192 tokens, but attention costs grow
  with the square of the length, so `Embed` cuts each text after 510 tokens
  (512 with `[CLS]` and `[SEP]`), dropping a trailing space, which the
  byte-level tokenizer would make a token of. A search document is about 130
  tokens, so this only touches unusually long summaries.
- **Weights: not in git; fetched, pinned and shipped in the image.** Mike
  chose on 2026-11-27 to keep the weights (195 MB) out of the repository's
  history. `internal/ai/builtinmodel` holds only `pins.sha256`, the Apache
  2.0 licence and a NOTICE. `internal/ai/cmd/fetchmodel` downloads the files,
  writes each one only if its sha256 matches its pin, and does nothing when
  the directory already matches. `make model` fetches into
  `models/granite-embedding-small-english-r2` (gitignored), and `make test` runs it first, so
  CI and cloud sessions get the files without a workflow change. The
  Dockerfile fetches them in a stage of its own, which reruns only when the
  pins or the fetcher change, and the image ships them with the NOTICE and
  licence at `/usr/share/mithrandir/models/granite-embedding-small-english-r2`
  (`MITHRANDIR_MODELS_BUILTIN_DIR`). At run time the files are read from
  `models.builtin_dir` and checked against the pins again before loading;
  missing or changed files are `ErrBuiltinNotInstalled`. Nothing is
  downloaded at run time, which keeps the spec's "never auto-pull models"
  rule. The binary grows from about 24 MB to about 80 MB unstripped (55 MB
  stripped, as the image builds it) for hugot and GoMLX, and the image by
  about 250 MB.
- **Pinned source: a Hugging Face revision.** The files are the ONNX export
  `onnx-community/granite-embedding-small-english-r2-ONNX` at commit
  `1dc7835ba0cb9c76a3618d0bf0c427c97671b3c8`: `onnx/model.onnx` with its
  weights in `onnx/model.onnx_data`, and `tokenizer.json`. A commit URL
  always resolves to the same bytes, and the pins check them anyway. The
  first version of this ADR took all-MiniLM-L6-v2 from an npm mirror because
  cloud sessions could not reach Hugging Face; Mike allowed it on
  2026-11-28.
- **Why this model.** Mithrandir will be open sourced under Apache 2.0, and
  Mike decided on 2026-11-28 not to ship a model fine-tuned on MS MARCO,
  whose terms are non-commercial; all-MiniLM-L6-v2 was. IBM's Granite
  embedding models are Apache 2.0, and their model cards say they were
  trained only on permissively licensed data and IBM's own, leaving MS MARCO
  out for that reason. On `make eval-embeddings` (ADR 0012's 506 films and
  60 queries, 4-vCPU cloud box, `GOEXPERIMENT=simd`):

  | Model | Recall@10 | `BenchmarkBuiltinEmbed` with SIMD | without |
  | --- | --- | --- | --- |
  | all-MiniLM-L6-v2 (before) | 0.641 | 49 docs/s | 6.6 docs/s |
  | granite-embedding-30m-english | 0.575 | 71 docs/s | 4.5 docs/s |
  | granite-embedding-small-english-r2 | 0.733 | 35 docs/s | 1.8 docs/s |

  The small r2 model finds the most, so it is the one. It costs speed: a
  5,000-film library first indexes in about 2.5 minutes on amd64 and about
  45 minutes where SIMD does not apply (arm64 today). Later syncs embed only
  new or changed films.
- **The model name moves with it.** Migration 0023 renames a builtin role's
  model from `all-minilm-l6-v2` to the new name, so the role keeps working
  and the index fingerprint changes, which re-embeds the library.
- **Reference vectors from an independent runtime.**
  `testdata/embeddings/builtin/reference.py` computes vectors for five texts
  with ONNX Runtime and Hugging Face tokenizers in Python, one of them longer
  than 512 tokens; the Go embedder must reach cosine 0.999 against each (it
  reaches 1.0000).
- **Speed needs `GOEXPERIMENT=simd`.** `BenchmarkBuiltinEmbed` embeds batches
  of 32 index documents of about 130 tokens; the numbers are in the table
  above. The experiment speeds up amd64 only; arm64 runs at the slower rate
  until Go's SIMD support covers it. `make build`, `make dev`, the
  Dockerfile and goreleaser set the flag for every target (#220): arm64
  builds compile with it and fall back to the plain Go kernels, so no target
  needs a separate build. Tests run without it.

## Consequences

- Builds need huggingface.co: `make test`, `make image` and Railway's image
  build fetch about 197 MB (once per CI job; `make model` skips a file that
  already matches). If the revision ever disappears, the pins still say
  exactly which bytes to restore from another copy.
- `go test ./internal/ai/` without `make model` fails with "run make model"
  rather than skipping. The release binaries from goreleaser do not carry
  the model, so the builtin provider works in the image only until goreleaser
  packs it too (separate issue, with the build flags).
- Every image is about 250 MB bigger, whether or not the admin uses the
  builtin provider. Loading the model costs about a second and a few hundred
  MB of memory, only once the provider is used.
- Under the race detector the reference test takes about a minute on the
  4-vCPU box, since the network runs in pure Go without SIMD.
- hugot and GoMLX are young, fast-moving dependencies; their upgrades should
  re-run the reference test and the benchmark. hugot logged no dynamic-shape
  warning on this model with v0.9.0.
