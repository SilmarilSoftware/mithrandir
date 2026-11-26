package fakellm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// The Ollama native API: POST /api/chat and POST /api/embed, as Genkit's
// Ollama plugin calls them. Replies follow the same script as /v1.

// ollamaTime is the fixed created_at of every reply, so replies are stable.
const ollamaTime = "1970-01-01T00:00:00Z"

func (f *Fake) ollamaChat(w http.ResponseWriter, r *http.Request) {
	var req chatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		f.fail(w, http.StatusBadRequest, fmt.Errorf("fakellm: bad chat request: %w", err))
		return
	}
	_, step, ok := f.nextStep(w, req)
	if !ok {
		return
	}
	if !req.Stream {
		writeJSON(w, http.StatusOK, ollamaChunk(req.Model, ollamaMessage(step.Reply), &step.Reply))
		return
	}
	// A stream is one JSON object per line: text one word at a time, tool
	// calls in one line, then a final line with done set and the counts.
	w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(w)
	send := func(v any) {
		_ = enc.Encode(v)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
	}
	if len(step.Reply.ToolCalls) > 0 {
		send(ollamaChunk(req.Model, ollamaMessage(step.Reply), nil))
	} else {
		for _, word := range strings.SplitAfter(step.Reply.Text, " ") {
			send(ollamaChunk(req.Model, map[string]any{"role": "assistant", "content": word}, nil))
		}
	}
	send(ollamaChunk(req.Model, map[string]any{"role": "assistant", "content": ""}, &step.Reply))
}

// ollamaChunk is one chat reply object. Only the last one, given the whole
// reply, has done set and carries the reply's token counts.
func ollamaChunk(model string, msg map[string]any, done *Reply) map[string]any {
	c := map[string]any{"model": model, "created_at": ollamaTime, "message": msg, "done": done != nil}
	if done != nil {
		in, out := done.tokens()
		c["done_reason"] = "stop"
		c["prompt_eval_count"] = in
		c["eval_count"] = out
	}
	return c
}

// ollamaMessage is the assistant message for reply. Ollama tool calls carry
// no ID and their arguments are a JSON object, not a string.
func ollamaMessage(reply Reply) map[string]any {
	if len(reply.ToolCalls) == 0 {
		return map[string]any{"role": "assistant", "content": reply.Text}
	}
	calls := make([]map[string]any, len(reply.ToolCalls))
	for i, tc := range reply.ToolCalls {
		args := tc.Arguments
		if len(args) == 0 {
			args = json.RawMessage(`{}`)
		}
		calls[i] = map[string]any{"function": map[string]any{"name": tc.Name, "arguments": args}}
	}
	return map[string]any{"role": "assistant", "content": "", "tool_calls": calls}
}

func (f *Fake) ollamaEmbed(w http.ResponseWriter, r *http.Request) {
	model, inputs, dims, ok := f.embedRequest(w, r)
	if !ok {
		return
	}
	vecs := make([][]float64, len(inputs))
	for i, text := range inputs {
		vecs[i] = Embed(text, dims)
	}
	writeJSON(w, http.StatusOK, map[string]any{"model": model, "embeddings": vecs, "prompt_eval_count": len(inputs)})
}

// ollamaTags lists the script's models, as GET /api/tags does.
func (f *Fake) ollamaTags(w http.ResponseWriter, _ *http.Request) {
	models := make([]map[string]any, len(f.script.Models))
	for i, m := range f.script.Models {
		models[i] = map[string]any{"name": m, "model": m, "modified_at": ollamaTime, "size": 0}
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}
