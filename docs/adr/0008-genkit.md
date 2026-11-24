# 0008. Genkit Go v1.14.0 behind internal/ai

Date: 2026-11-24. Status: accepted.

## Context

The spec picks Genkit Go, used thinly behind an interface Mithrandir owns, and
asks for the version to be pinned and for the APIs in use to be named. Genkit's
plugin APIs have changed between releases (several constructors in
`compat_oai` are already deprecated in v1.14.0), so an unplanned upgrade could
change how requests go out.

## Decision

- `github.com/firebase/genkit/go` is pinned at **v1.14.0** (released
  2026-10-19) in `go.mod`. Upgrades are deliberate pull requests that rerun the
  provider tests.
- Only `internal/ai` imports Genkit. `internal/buildtools` has a test that
  fails if any other Go file does.
- `internal/ai` exposes `Model` (`Chat` with tools, streaming and optional
  structured output, plus `Capabilities`), `Embedder`, `Tool`/`NewTool` and
  `Structured[T]`. Its types are Mithrandir's; no Genkit type leaks out.
- Each provider gets its own Genkit instance (`genkit.Init` with one plugin),
  so providers configured from settings never share a registry.

APIs used:

- `genkit.Init`, `genkit.RegisterAction`, `genkit.Generate`, `genkit.Embed`.
- Generate options: `WithModel`, `WithMessages`, `WithSystem`, `WithTools`,
  `WithMaxTurns`, `WithOutputType`, `WithStreaming`, `WithUse` with
  `plugins/middleware.SoftToolErrors`.
- `ai.NewTool` with `WithInputSchema(core.InferSchemaMap(...))`, so a tool's
  schema is generated from its Go input type.
- `plugins/compat_oai.OpenAICompatible` with `NewModel` and `NewEmbedder` for
  every OpenAI-compatible base URL.
- `plugins/anthropic.Anthropic` for Claude models, with `APIKey`, `BaseURL`,
  `Opts` (only `option.WithHTTPClient`, for recorded tests) and `Models`, which
  carries the caller's stated capabilities for each model before
  `genkit.LookupModel` resolves it. Anthropic has no embeddings, so its
  embedders return `ai.ErrEmbeddingsUnsupported`. The provider always sets the
  key and base URL itself, so `ANTHROPIC_*` environment variables never apply.

Not used: flows, prompts and dotprompt files, the dev UI and reflection server
(off unless `GENKIT_ENV=dev`), retrievers, evaluators, resumable tools and
interrupts, background models, and the preview agent APIs.

Behaviour fixed by this layer rather than by Genkit defaults:

- Tool failures (an error, a panic, input that fails the schema, an unknown
  tool name) come back to the model as `{"error": "..."}` tool results. The
  tool wrapper catches errors and panics itself, and `SoftToolErrors` covers
  the cases Genkit rejects before the tool runs.
- A request cannot set both tools and structured output
  (`ai.ErrToolsWithSchema`), following the spec's warning about small local
  models.
- Capabilities are stated by the caller, not discovered. A model without
  `JSONSchema` gets the schema as prompt instructions; one with it gets a
  `json_schema` response format. A model without `Streaming` delivers its
  reply to `OnText` once, at the end.
- The tool loop is capped at `DefaultMaxToolTurns` (5) unless a request asks
  for another limit.

## Consequences

Ollama, Anthropic and Google providers are later issues; each adds a
constructor in `internal/ai` and reuses the same `Model` and `Embedder`
wrappers. Genkit logs one `INFO Genkit initialized` line per provider through
the default `slog` logger.
