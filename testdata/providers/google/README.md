# Google (Gemini) provider recordings

Each file holds the HTTP exchanges of one `TestContractGoogle<Name>` test in
`internal/ai/google_contract_test.go`: the request path and body the provider
sent, and the response it got back (a JSON body, or `events` for a streamed
reply). No headers are stored.

Recorded from the live Gemini API (gemini-3.5-flash-lite and gemini-embedding-001) on 2026-12-10.
Refresh them with:

```sh
MITHRANDIR_CONTRACT_GOOGLE_KEY=... MITHRANDIR_CONTRACT_RECORD=1 make contract-providers
```

`models.json` is the live `GET /v1beta/models?pageSize=1000` answer from the
same day, for `TestListModelsGoogle` and the API test.
