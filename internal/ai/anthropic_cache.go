package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/option"
)

// Anthropic caches a prompt prefix only when the request asks for it
// (docs/adr/0026-anthropic-prompt-caching.md). Genkit's Anthropic plugin
// cannot ask yet, so anthropicCaching edits each Messages API request body on
// its way out. When the plugin can mark cache breakpoints itself
// (genkit-ai/genkit PR 5103), delete this file and its one call in
// anthropic.go; the contract tests check the request body, not how the
// marker got there.

// ephemeral is a cache breakpoint with the default 5-minute lifetime.
var ephemeral = json.RawMessage(`{"type":"ephemeral"}`)

// anthropicCaching returns the request option that marks every Messages API
// request for caching.
func anthropicCaching() option.RequestOption {
	return option.WithMiddleware(func(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
		if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/v1/messages") || req.Body == nil {
			return next(req)
		}
		body, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("ai: read the Anthropic request: %w", err)
		}
		// A body this cannot parse goes out as it is, uncached.
		if marked, err := markCacheBreakpoints(body); err == nil {
			body = marked
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
		req.ContentLength = int64(len(body))
		return next(req)
	})
}

// markCacheBreakpoints adds up to two breakpoints to a Messages API request
// body. A breakpoint on the last block of the fixed prefix, which Anthropic
// orders tools, then system, gives that shared part a read point of its own
// even when the messages after it change.
//
// A request with tools also gets the top-level cache_control, which caches
// up to the last cacheable block, so the cached prefix follows a tool loop
// as it grows: the next round resends these messages. A request without
// tools is a single call (categorize, new media, a structured draft) whose
// messages are never sent again, so caching them would only pay the write
// price, 1.25 times the input price, for nothing.
func markCacheBreakpoints(body []byte) ([]byte, error) {
	var req map[string]json.RawMessage
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, err
	}
	if _, ok := req["cache_control"]; !ok && hasBlocks(req["tools"]) {
		req["cache_control"] = ephemeral
	}
	for _, key := range []string{"system", "tools"} {
		var blocks []map[string]json.RawMessage
		if raw, ok := req[key]; !ok || json.Unmarshal(raw, &blocks) != nil || len(blocks) == 0 {
			continue
		}
		blocks[len(blocks)-1]["cache_control"] = ephemeral
		raw, err := marshalJSON(blocks)
		if err != nil {
			return nil, err
		}
		req[key] = raw
		break
	}
	return marshalJSON(req)
}

// hasBlocks reports whether raw is a non-empty JSON array.
func hasBlocks(raw json.RawMessage) bool {
	var blocks []json.RawMessage
	return json.Unmarshal(raw, &blocks) == nil && len(blocks) > 0
}

// marshalJSON encodes v without escaping HTML characters, so prompt text
// keeps its bytes. Map keys are sorted, so equal prompts encode equally.
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
