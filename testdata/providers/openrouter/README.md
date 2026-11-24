# OpenRouter fixtures

`models.json` is a trimmed `GET https://openrouter.ai/api/v1/models` response:
three models, chosen so one reports tools and structured outputs, one tools
only, and one neither. It was written by hand in the shape OpenRouter
documents, because the sandbox that wrote it could not reach openrouter.ai.
Replace it with a real trimmed response when convenient; the endpoint needs
no key.
