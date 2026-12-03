# 0026. Anthropic prompt caching through a request middleware

Date: 2026-12-02. Status: accepted. Amended 2026-12-03 (top-level marker only with tools; cache metrics).

## Context

Anthropic caches a prompt prefix only when the request asks for it with
`cache_control`; OpenAI and Gemini cache repeated prefixes on their own. Chat
sends the same system prompt and tools on every model call of a turn, and each
tool round resends the conversation so far, so without caching every call pays
the full input price for all of it (#431).

Genkit's Go Anthropic plugin (v1.14.0) reads the cache counters from responses
but has no way to set `cache_control` on a request: it builds the system blocks
from text alone, and its config refuses a system prompt. Upstream work to add it
through message metadata is open (genkit-ai/genkit PR 5103, issue 5598).

## Decision

- `internal/ai/anthropic_cache.go` adds an anthropic-sdk-go request middleware
  to the Anthropic provider. On each `POST .../v1/messages` it rewrites the JSON
  body to add:
  - on a request with tools (a chat tool round), the top-level
    `cache_control: {"type": "ephemeral"}`, Anthropic's automatic caching,
    which places a breakpoint on the last cacheable block, so the cached
    prefix moves forward as a conversation grows. A request without tools is
    a single call (categorize, new media, a structured draft) whose messages
    are never resent: marking them would only pay the 1.25 times write price
    for an entry nothing reads, so it does not get this marker; and
  - a breakpoint on the last block of the fixed prefix (Anthropic orders it
    tools, then system): the last system block, or the last tool when there is
    no system prompt. Every call then has a read point for the shared part,
    even when everything after it changes, once that part reaches the
    model's minimum.
- Both use the 5-minute lifetime. Two of Anthropic's four breakpoints are used.
- A body the middleware cannot parse is sent unchanged, uncached. Other requests
  (the model list) are not touched.
- Prompts stay byte-stable between calls: the system prompts are constants, and
  tools go out in the registry's order. A contract test checks that the two
  calls of a chat turn send the same tools and system bytes.
- `ai.Usage` and `ai_usage` (migration 0038) record cache reads and writes
  apart, and `mithrandir_ai_tokens_total` counts them under the directions
  `cache_read` and `cache_write`, so a hit rate can be checked without the
  provider's console. They stay part of the input tokens, as Genkit reports
  them, so the monthly token cap counts them as before. Any provider whose Genkit plugin
  reports cached tokens is recorded the same way; only Anthropic's is asked to
  cache.
- `Price.UsageCost` prices a cache read at 0.1 times the input price and a
  write at 1.25 times it. The pre-run categorize estimate assumes no cache:
  whether a batch's prefix reaches the model's minimum is not known in advance.

## When upgrading Genkit

If the Anthropic plugin can mark cache breakpoints itself (PR 5103 merged), set
the breakpoints its way, then delete `internal/ai/anthropic_cache.go` and the
`anthropicCaching()` option in `internal/ai/anthropic.go`. The contract tests
check the request body and the recorded usage, not how the marker got there, so
they should pass unchanged.

## Consequences

- The first call with a new prefix costs 1.25 times the input price for the
  cached part; calls within five minutes that start with the same bytes read it
  back at a tenth.
- Prompts under the model's minimum (512 tokens on the current Claude models,
  up to 4,096 on older ones) are not cached and cost the same as before. The
  chat prefix (system prompt and tools) is about 1,700 tokens, so it caches on
  current models; on models with a 4,096 minimum chat caches only once the
  conversation and tool results pass it. Categorize's system prompt is about
  200 tokens and each group's prompt is its own, so categorize does not use
  the cache at all; only chat shows cache reads.
- The middleware depends on the Messages API body shape. A change there that it
  cannot parse only turns caching off.
