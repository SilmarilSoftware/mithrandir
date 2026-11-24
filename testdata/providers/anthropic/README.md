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
