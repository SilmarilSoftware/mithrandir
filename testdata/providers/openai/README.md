# OpenAI provider recordings

Each file holds the HTTP exchanges of one `TestContractOpenAI<Name>` test in
`internal/ai/openai_contract_test.go`: the request path and body the provider
sent, and the response it got back (a JSON body, or `events` for a streamed
reply). No headers are stored.

Chat with OpenAI's own API goes through the Responses API (`/v1/responses`),
because its reasoning models (GPT-6 Astra and later) refuse function tools on
`/v1/chat/completions`. The request bodies were captured from the provider;
the responses were written by hand in the Responses API format for
`gpt-6.3-astra`. Refresh them from the live API with:

```sh
MITHRANDIR_CONTRACT_OPENAI_KEY=... MITHRANDIR_CONTRACT_RECORD=1 make contract-providers
```

`MITHRANDIR_CONTRACT_OPENAI_MODEL` picks another model for a live run.
