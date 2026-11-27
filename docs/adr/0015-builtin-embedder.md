# 0015. A builtin embedder: all-MiniLM-L6-v2 in pure Go, weights in the binary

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
- **Weights: committed and embedded with `go:embed`.** `internal/ai/builtinmodel`
  holds Xenova's fp32 ONNX export (90 MB) and its tokenizer, unmodified, with
  the Apache 2.0 licence and a NOTICE. A test checks each file's sha256, so a
  changed file has to change the NOTICE, this ADR and the sums together.
  Nothing is downloaded at run time, which keeps the spec's "never auto-pull
  models" rule, and "one binary" stays true. The binary grows from about
  24 MB to about 171 MB (unstripped; the model is 90 MB and hugot with GoMLX
  about 57 MB).
- **Pinned source: npm.** Hugging Face is the upstream, but the cloud sessions
  that build Mithrandir cannot reach huggingface.co. The files come from the
  npm package `@maycombhq/embed-model@2.0.0-beta.1` (npm versions are
  immutable), which records the upstream revision
  `751bff37182d3f1213fa05d7196b954e230abad9`; an unrelated package carries
  byte-identical files, and the output matches sentence-transformers'
  published vector. `scripts/fetch-builtin-model.sh` re-fetches and checks
  them.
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
  until Go's SIMD support covers it. Setting the flag in the Dockerfile and
  goreleaser is a separate issue; tests run without it.

## Consequences

- The repository carries a 90 MB file in its history for good. A later model
  swap adds another; an exported int8 file would be about a quarter of the
  size, once onnx-gomlx runs quantized graphs well.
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
