# Anthropic provider recordings

Each file holds the HTTP exchanges of one `TestContractAnthropic<Name>` test in
`internal/ai/anthropic_contract_test.go`: the request path and body the
provider sent, and the response it got back (a JSON body, or `events` for a
streamed reply). No headers are stored.

The first versions were written by hand in the Messages API format, with the
request bodies captured from the provider. Refresh them from the live API with:

```sh
 MITHRANDIR_CONTRACT_ANTHROPIC_KEY=... MITHRANDIR_CONTRACT_RECORD=1 make contract-providers
```

`ChatTitles.json` runs the chat system prompt (`chat.SystemPrompt`) with the
`search_library` tool and checks the reply names films by title, never by the
aliases on the item cards. Its request bodies were captured from the provider
and its replies written by hand; recording it from the live API is the real
measure of the prompt.

Every Messages API request carries the prompt cache markers (ADR 0026): one on
the last system block, or on the last tool when there is no system prompt, and
the top-level `cache_control` only on a request with tools. `PromptCache.json` makes two
categorize-style calls with the same system prompt of over 4,096 tokens; its
request bodies were captured from the provider and its replies written by hand,
with the first writing the prompt to the cache and the second reading it back.
