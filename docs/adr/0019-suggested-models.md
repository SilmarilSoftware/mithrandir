# 0019. Suggested models per provider and hardware tier

Date: 2026-11-29. Status: accepted; the Ollama rows are guesses until the
real-model suite runs.

## Context

The model settings page suggested only an Embed model, hard-coded in the web
app. An admin who adds Ollama or a cloud provider got no hint for Chat or
Auto-categorize, nor for the context window their hardware can hold, and M3
requires Mithrandir to work on small models (issue #365).

## Decision

- **One table in Go**, `internal/ai/defaults.go`: rows of (preset, tier,
  role, model). The presets API (`GET /api/v1/admin/model-provider-presets`)
  serves each preset's `suggested` models and, for a host whose rows depend
  on the hardware, its `tiers`, so the web app holds no model names of its
  own for these jobs.
- **Ollama has three hardware tiers.** Each sets the context window a new
  provider starts with, and the settings page reads a saved provider's tier
  back from its context window (the largest tier that fits, else basic), so
  nothing new is stored.

  | Tier | Context | Chat and Auto-categorize |
  | --- | --- | --- |
  | basic (a CPU or a 4 GB GPU) | 4k | `qwen3:1.7b` |
  | standard (an 8 GB GPU) | 8k | `qwen3:4b` |
  | large (16 GB or more) | 16k | `qwen3:8b` |

  Embed is `embeddinggemma` on every tier, until ADR 0012's benchmark run is
  recorded. Qwen3 is Apache 2.0, calls tools and answers in JSON on Ollama
  (its model card and the Ollama library's `tools` tag). Auto-categorize
  needs a 4k window, so basic is the floor.
- **Cloud hosts suggest a mid model for Chat and the small one for
  Auto-categorize**, plus the host's embedding model where it has one:

  | Preset | Chat | Auto-categorize | Embed |
  | --- | --- | --- | --- |
  | Anthropic | `claude-sonnet-5-5` | `claude-haiku-5-5` | none |
  | OpenAI | `gpt-6.2-sol` | `gpt-6-luna` | `text-embedding-3-small` |
  | OpenRouter | `openai/gpt-6.2-sol` | `openai/gpt-6-luna` | `openai/text-embedding-3-small` |

  OpenAI's names come from its models and deprecations pages as read on
  2026-11-29: `gpt-5-mini` and `gpt-5-nano` shut down on 2026-12-11.
  `gpt-6.1-terra` is cheaper for Chat but calls tools only through the
  Responses API, and Mithrandir uses Chat Completions. Google has no rows
  until Mithrandir can call it.
- **A suggestion is only shown.** The settings page offers it, with one
  click to pick it, only for a job with no model picked. Nothing picks a
  suggestion automatically or replaces a picked model, and the builtin
  embedder stays the instance default (ADR 0012, ADR 0015).
- **Tests keep the table honest**: every row names a supported preset and a
  role it serves, Chat rows need a host with tool calls, Embed rows a host
  with embeddings, and a host with a price table must price its suggestion.

## Revisiting

Revisit when the real-model suite (design in PR #305) runs: its scores
replace the Ollama guesses, tier by tier. Revisit a cloud row when its
provider deprecates the model, and add Google's rows with its adapter.
Changing a row is a one-line change to the table and this ADR.

## Consequences

The web app's older Embed constants (`suggestedEmbedModel` and
`cloudEmbedModels`) still drive the Embed hint and the cloud embedding offer;
moving them onto the table is a follow-up.
