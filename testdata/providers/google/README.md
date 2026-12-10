# Google (Gemini) provider recordings

Each file holds the HTTP exchanges of one `TestContractGoogle<Name>` test in
`internal/ai/google_contract_test.go`: the request path and body the provider
sent, and the response it got back (a JSON body, or `events` for a streamed
reply). No headers are stored.

The first versions were written by hand in the Gemini API format, with the
request bodies captured from the provider. Their thought signatures are
random bytes, and their embedding vectors are four numbers long where the
live API returns 768. Refresh them from the live API with:

```sh
MITHRANDIR_CONTRACT_GOOGLE_KEY=... MITHRANDIR_CONTRACT_RECORD=1 make contract-providers
```

`models.json` is a model list in the shape of `GET /v1beta/models`, for
`TestListModelsGoogle`.
