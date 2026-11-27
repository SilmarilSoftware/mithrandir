# Voyage AI provider recordings

Each file holds the HTTP exchanges of one `TestContractVoyage<Name>` test in
`internal/ai/voyage_contract_test.go`: the request path and body the provider
sent, and the response it got back. No headers are stored.

The first version was written by hand in the shape of Voyage's embeddings API
reference (https://docs.voyageai.com/reference/embeddings-api), with the
request body captured from the provider and the vectors cut to eight numbers.
Voyage lists only `null` and `base64` for `encoding_format`, so the provider
sends `null` where other OpenAI-compatible hosts get `float`. Refresh the
recording from the live API with:

```sh
MITHRANDIR_CONTRACT_VOYAGE_KEY=... MITHRANDIR_CONTRACT_RECORD=1 make contract-providers
```
