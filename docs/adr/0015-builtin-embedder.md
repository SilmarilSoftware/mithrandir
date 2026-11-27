# 0015. A builtin embedder: all-MiniLM-L6-v2 in pure Go, weights fetched and pinned

Date: 2026-11-27. Status: accepted.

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
  model, `all-minilm-l6-v2` (384 dimensions), and only the `embed` role:
  `CanChat` is false, so picking it for `chat` or `categorize` is a 422, and
  its chat model answers `ErrChatUnsupported`. The model list is that one
  name. Migration 0019 widens the `ai_providers.type` check; it rebuilds the
  two tables that reference `ai_providers` as well, because SQLite cannot
  change a CHECK in place and foreign keys stay on inside goose's transaction.
  The index fingerprint already covers provider type, model and dimensions,
  so switching to or from it re-embeds.
- **Runtime: hugot with its Go backend (GoMLX).** hugot loads the ONNX graph
  through onnx-gomlx and runs it on GoMLX's pure-Go `simplego` backend; it
  tokenizes with go-huggingface's tokenizer and mean-pools and normalizes as
  sentence-transformers does. Only `internal/ai` imports hugot, GoMLX or
  go-huggingface; the rest of the app sees `ai.Embedder`. The model loads on
  first use, once per process, and runs one batch at a time.
- **We cut long texts ourselves.** hugot does not truncate with its Go
  tokenizer, and the network fails on inputs over 512 tokens. `Embed` cuts
  each text after 254 word pieces (256 with `[CLS]` and `[SEP]`), which is
  sentence-transformers' `max_seq_length` for this model. A search document
  is about 130 tokens, so this only touches unusually long summaries.
- **Weights: not in git; fetched, pinned and shipped in the image.** Mike
  chose on 2026-11-27 to keep the 90 MB weights out of the repository's
  history. `internal/ai/builtinmodel` holds only `pins.sha256`, the Apache
  2.0 licence and a NOTICE. `internal/ai/cmd/fetchmodel` downloads the files,
  writes each one only if its sha256 matches its pin, and does nothing when
  the directory already matches. `make model` fetches into
  `models/all-minilm-l6-v2` (gitignored), and `make test` runs it first, so
  CI and cloud sessions get the files without a workflow change. The
  Dockerfile fetches them in a stage of its own, which reruns only when the
  pins or the fetcher change, and the image ships them with the NOTICE and
  licence at `/usr/share/mithrandir/models/all-minilm-l6-v2`
  (`MITHRANDIR_MODELS_BUILTIN_DIR`). At run time the files are read from
  `models.builtin_dir` and checked against the pins again before loading;
  missing or changed files are `ErrBuiltinNotInstalled`. Nothing is
  downloaded at run time, which keeps the spec's "never auto-pull models"
  rule. The binary grows from about 24 MB to about 80 MB unstripped (55 MB
  stripped, as the image builds it) for hugot and GoMLX, and
  the image by about 150 MB.
- **Pinned source: npm.** Hugging Face is the upstream, but the cloud sessions
  that build Mithrandir cannot reach huggingface.co. The files come from the
  npm package `@maycombhq/embed-model@2.0.0-beta.1` (npm versions are
  immutable), which records the upstream revision
  `751bff37182d3f1213fa05d7196b954e230abad9`; an unrelated package carries
  byte-identical files, and the output matches sentence-transformers'
  published vector.
- **Reference vectors from an independent runtime.**
  `testdata/embeddings/builtin/reference.py` computes vectors for five texts
  with ONNX Runtime and Hugging Face tokenizers in Python, one of them longer
  than 256 tokens; the Go embedder must reach cosine 0.99 against each (it
  reaches 1.0000).
- **Speed needs `GOEXPERIMENT=simd`.** `BenchmarkBuiltinEmbed` embeds batches
  of 32 index documents of about 130 tokens. On the 4-vCPU cloud box it
  measures 49 documents per second with `GOEXPERIMENT=simd` and 6.6 without,
  so a 5,000-movie library indexes in under 2 minutes with it and about 13
  without. The experiment speeds up amd64 only; arm64 runs at the slower rate
  until Go's SIMD support covers it. `make build`, `make dev`, the
  Dockerfile and goreleaser set the flag for every target (#220): arm64
  builds compile with it and fall back to the plain Go kernels, so no target
  needs a separate build. Tests run without it.

## Consequences

- Builds need the npm registry: `make test`, `make image` and Railway's image
  build fetch about 90 MB (once per CI job; `make model` skips the download
  when the files already match). If the package ever disappears, the pins
  still say exactly which bytes to restore from another copy.
- `go test ./internal/ai/` without `make model` fails with "run make model"
  rather than skipping. The release binaries from goreleaser do not carry
  the model, so the builtin provider works in the image only until goreleaser
  packs it too (separate issue, with the build flags).
- Every image is about 150 MB bigger, whether or not the admin uses the
  builtin provider. Loading the model costs about a second and a few hundred
  MB of memory, only once the provider is used.
- Under the race detector the reference test takes about 12 seconds, since
  the network runs in pure Go without SIMD.
- hugot and GoMLX are young, fast-moving dependencies; their upgrades should
  re-run the reference test and the benchmark. hugot logged no dynamic-shape
  warning on this model with v0.9.0.
- The model card lists MS MARCO among the fine-tuning datasets, and MS MARCO's
  own terms are non-commercial. Mithrandir ships the weights under the model's
  Apache 2.0 licence, as the wider ecosystem does; whether that needs more
  than the NOTICE is Mike's call before the builtin model becomes the default.
