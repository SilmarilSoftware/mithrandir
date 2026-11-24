# 0009. Ollama provider through Genkit's native Ollama plugin

Date: 2026-11-24. Status: accepted.

## Context

The spec lists Ollama next to the OpenAI-compatible plugin group and asks that
small local models never get tools and a JSON-schema constraint in one request.
Ollama can be reached through its `/v1` OpenAI-compatible endpoint or its
native API. Genkit v1.14.0 (ADR 0008) ships `plugins/ollama` for the native
API.

## Decision

- `ai.NewOllama(ctx, OllamaConfig{BaseURL, APIKey, Timeout})` uses
  `plugins/ollama` (`DefineModel` with type `chat`, so requests go to
  `/api/chat`, and `DefineEmbedder`, which calls `/api/embed`). Admins who
  prefer `/v1` can still configure Ollama as an OpenAI-compatible host.
- The plugin has no way to send Ollama's `format` schema, so an Ollama model
  always reports `JSONSchema: false` and is registered with Genkit's
  `ConstrainedSupportNone`. Structured output is asked for in the prompt and
  parsed. Tools and structured output stay refused together
  (`ai.ErrToolsWithSchema`), as for every provider.
- A request times out after `DefaultOllamaTimeout` (5 minutes) unless the
  config says otherwise. Genkit's default of 30 seconds is too short for a
  local model on modest hardware.
- An `Authorization` header is always set (a bearer key when configured, a bare
  `Bearer` otherwise), so the plugin never falls back to the process's
  `OLLAMA_API_KEY` environment variable.
- The plugin needs a positive embedding dimension, which it only keeps as
  metadata; Mithrandir passes 1 and uses the length of the vectors it gets.
- Mithrandir never pulls models and does not call `/api/tags` or `/api/show`;
  the capabilities a model has are stated by the caller, as for other
  providers.
- fakellm serves `/api/chat` (plain and NDJSON streaming) and `/api/embed`
  from the same scripts as `/v1`, and the provider tests run against it.

## Consequences

Known limits of the plugin, accepted for now: an error returned by a streaming
`OnText` callback does not stop an Ollama stream, and Ollama tool calls carry
no ID, so `ToolCall.ID` is empty for this provider.
