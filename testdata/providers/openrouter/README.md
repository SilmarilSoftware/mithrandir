# OpenRouter fixtures

`models.json` is a trimmed `GET https://openrouter.ai/api/v1/models` response:
three models, chosen so one reports tools and structured outputs, one tools
only, and one neither. It was written by hand in the shape OpenRouter
documents, because the sandbox that wrote it could not reach openrouter.ai.
Replace it with a real trimmed response when convenient; the endpoint needs
no key.

## Recordings

Each other file holds the HTTP exchanges of one `TestContractOpenRouter<Name>`
test in `internal/ai/openrouter_contract_test.go`, in the same format as the
Anthropic recordings: the request path and body the provider sent, and the
response it got back. No headers are stored.

`Embed.json` embeds two texts with `openai/text-embedding-3-small` through
`POST /api/v1/embeddings`. The first version was written by hand in the
OpenAI embeddings format OpenRouter returns, with seeded random unit vectors
of the model's 1536 dimensions and the request body captured from the
provider. Refresh it from the live API with:

```sh
MITHRANDIR_CONTRACT_OPENROUTER_KEY=... MITHRANDIR_CONTRACT_RECORD=1 make contract-providers
```
