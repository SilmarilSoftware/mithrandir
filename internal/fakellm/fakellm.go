// Package fakellm is an owned fake of a model server, for tests and demo
// mode. It speaks the OpenAI-compatible API under /v1 and Ollama's native API
// under /api. Chat replies on either follow the same script, one step per
// request; embeddings are derived from the input text so search results are
// stable.
package fakellm

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// Fake is the fake model server. It is safe for concurrent use.
type Fake struct {
	script Script
	mux    *http.ServeMux

	mu       sync.Mutex
	next     int    // the next step of an ordered script
	used     []bool // the steps taken so far
	errs     []error
	requests []Request
}

// Request is a chat request the fake received: its model and the text of
// each message, system prompt included.
type Request struct {
	Model    string
	Messages []RequestMessage
}

// RequestMessage is one message of a Request.
type RequestMessage struct {
	Role, Text string
}

// Requests returns the chat requests received so far, in order.
func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

// New returns a Fake that follows script.
func New(script Script) *Fake {
	f := &Fake{script: script, mux: http.NewServeMux(), used: make([]bool, len(script.Steps))}
	f.mux.HandleFunc("POST /v1/chat/completions", f.chat)
	f.mux.HandleFunc("POST /v1/embeddings", f.embeddings)
	f.mux.HandleFunc("GET /v1/models", f.models)
	f.mux.HandleFunc("POST /api/chat", f.ollamaChat)
	f.mux.HandleFunc("POST /api/embed", f.ollamaEmbed)
	f.mux.HandleFunc("GET /api/tags", f.ollamaTags)
	return f
}

// ServeHTTP implements http.Handler.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) { f.mux.ServeHTTP(w, r) }

// AssertDone returns an error describing every request the script did not
// expect and every step that was never used. Tests call it at the end.
func (f *Fake) AssertDone() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	errs := slices.Clone(f.errs)
	left := 0
	for _, u := range f.used {
		if !u {
			left++
		}
	}
	if left > 0 {
		errs = append(errs, fmt.Errorf("fakellm: %d of %d steps unused", left, len(f.script.Steps)))
	}
	return errors.Join(errs...)
}

type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type chatRequest struct {
	Model    string    `json:"model"`
	Messages []message `json:"messages"`
	Stream   bool      `json:"stream"`
	// StreamOptions asks a stream for a final chunk with the token counts.
	StreamOptions struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
}

// fail records an unexpected request and answers 500 with the reason.
func (f *Fake) fail(w http.ResponseWriter, status int, err error) {
	f.mu.Lock()
	f.errs = append(f.errs, err)
	f.mu.Unlock()
	writeJSON(w, status, map[string]any{"error": map[string]any{"message": err.Error(), "type": "fakellm"}})
}

func (f *Fake) chat(w http.ResponseWriter, r *http.Request) {
	var req chatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		f.fail(w, http.StatusBadRequest, fmt.Errorf("fakellm: bad chat request: %w", err))
		return
	}
	n, step, ok := f.nextStep(w, req)
	if !ok {
		return
	}
	id := fmt.Sprintf("chatcmpl-fake-%d", n+1)
	if req.Stream {
		streamReply(w, id, req.Model, step.Reply, req.StreamOptions.IncludeUsage)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "object": "chat.completion", "created": 0, "model": req.Model,
		"choices": []map[string]any{{"index": 0, "message": assistant(step.Reply), "finish_reason": finish(step.Reply)}},
		"usage":   usage(step.Reply),
	})
}

// usage is the OpenAI usage object for reply.
func usage(reply Reply) map[string]int {
	in, out := reply.tokens()
	return map[string]int{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out}
}

// nextStep records req and takes its step: the next one, or for an
// unordered script the first unused one it matches. When there is no step
// to take it answers with the script's fallback, if it has one. When the
// request does not match, it answers with an error and reports false.
func (f *Fake) nextStep(w http.ResponseWriter, req chatRequest) (int, Step, bool) {
	rec := Request{Model: req.Model}
	for _, m := range req.Messages {
		rec.Messages = append(rec.Messages, RequestMessage{Role: m.Role, Text: text(m.Content)})
	}
	f.mu.Lock()
	f.requests = append(f.requests, rec)
	n := len(f.requests) - 1
	if f.script.Unordered {
		match := f.matchStep
		if f.script.Repeat {
			match = f.repeatStep
		}
		step, ok := match(req)
		f.mu.Unlock()
		switch {
		case ok:
			return n, step, true
		case f.script.Fallback != nil:
			return n, Step{Reply: *f.script.Fallback}, true
		}
		f.fail(w, http.StatusInternalServerError, fmt.Errorf("fakellm: no unused step matches chat request %d for model %q, last user message %q",
			n+1, req.Model, lastUser(req.Messages)))
		return n, Step{}, false
	}
	i := f.next
	if i < len(f.script.Steps) {
		f.next++
		f.used[i] = true
	}
	f.mu.Unlock()
	if i >= len(f.script.Steps) && f.script.Fallback != nil {
		return n, Step{Reply: *f.script.Fallback}, true
	}
	if i >= len(f.script.Steps) {
		f.fail(w, http.StatusInternalServerError, fmt.Errorf("fakellm: chat request %d for model %q but no step left in the script", n+1, req.Model))
		return n, Step{}, false
	}
	step := f.script.Steps[i]
	if err := step.Expect.check(req); err != nil {
		f.fail(w, http.StatusInternalServerError, fmt.Errorf("fakellm: step %d %w", i+1, err))
		return n, Step{}, false
	}
	return n, step, true
}

// matchStep takes the first unused step that req matches. The caller holds
// f.mu.
func (f *Fake) matchStep(req chatRequest) (Step, bool) {
	// The last user message is read once: a long script would otherwise
	// decode and quote it for every step it passes over.
	last := lastUser(req.Messages)
	for i, st := range f.script.Steps {
		if !f.used[i] && st.Expect.matches(req.Model, last) {
			f.used[i] = true
			return st, true
		}
	}
	return Step{}, false
}

// repeatStep takes req's step as Script.Repeat describes, whatever came
// before. The caller holds f.mu.
func (f *Fake) repeatStep(req chatRequest) (Step, bool) {
	last := lastUser(req.Messages)
	var closest []int
	longest := -1
	for i, st := range f.script.Steps {
		if !st.Expect.matches(req.Model, last) {
			continue
		}
		switch n := len(st.Expect.LastUserContains); {
		case n > longest:
			closest, longest = []int{i}, n
		case n == longest:
			closest = append(closest, i)
		}
	}
	turn := repliesSinceUser(req.Messages)
	if turn >= len(closest) {
		return Step{}, false
	}
	f.used[closest[turn]] = true
	return f.script.Steps[closest[turn]], true
}

// repliesSinceUser counts the assistant messages after the last user
// message: how far the model has got in answering it.
func repliesSinceUser(msgs []message) int {
	n := 0
	for i := len(msgs) - 1; i >= 0 && msgs[i].Role != "user"; i-- {
		if msgs[i].Role == "assistant" {
			n++
		}
	}
	return n
}

// matches reports whether a request for model whose last user message is
// last is what e expects.
func (e Expect) matches(model, last string) bool {
	return (e.Model == "" || e.Model == model) && strings.Contains(last, e.LastUserContains)
}

// check returns how req differs from what e expects, or nil.
func (e Expect) check(req chatRequest) error {
	if e.Model != "" && e.Model != req.Model {
		return fmt.Errorf("expected model %q, got model %q", e.Model, req.Model)
	}
	if e.LastUserContains != "" {
		if last := lastUser(req.Messages); !strings.Contains(last, e.LastUserContains) {
			return fmt.Errorf("expected the last user message to contain %q, got %q", e.LastUserContains, last)
		}
	}
	return nil
}

// lastUser returns the text of the last user message.
func lastUser(msgs []message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return text(msgs[i].Content)
		}
	}
	return ""
}

// text returns a message's text, whether its content is a string or a list
// of parts.
func text(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(content, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

func toolCalls(reply Reply) []map[string]any {
	calls := make([]map[string]any, len(reply.ToolCalls))
	for i, tc := range reply.ToolCalls {
		args := string(tc.Arguments)
		if args == "" {
			args = "{}"
		}
		calls[i] = map[string]any{
			"index": i, "id": fmt.Sprintf("call_%d", i+1), "type": "function",
			"function": map[string]any{"name": tc.Name, "arguments": args},
		}
	}
	return calls
}

func assistant(reply Reply) map[string]any {
	if len(reply.ToolCalls) > 0 {
		return map[string]any{"role": "assistant", "content": nil, "tool_calls": toolCalls(reply)}
	}
	return map[string]any{"role": "assistant", "content": reply.Text}
}

func finish(reply Reply) string {
	if len(reply.ToolCalls) > 0 {
		return "tool_calls"
	}
	return "stop"
}

// streamReply writes the reply as server-sent chunks: text one word at a
// time, tool calls in one chunk, then a finish chunk, a usage chunk when
// asked for, and [DONE].
func streamReply(w http.ResponseWriter, id, model string, reply Reply, withUsage bool) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	write := func(chunk map[string]any) {
		chunk["id"], chunk["object"], chunk["created"], chunk["model"] = id, "chat.completion.chunk", 0, model
		b, _ := json.Marshal(chunk)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
	}
	send := func(delta map[string]any, finishReason any) {
		write(map[string]any{"choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": finishReason}}})
	}
	if len(reply.ToolCalls) > 0 {
		send(map[string]any{"role": "assistant", "tool_calls": toolCalls(reply)}, nil)
	} else {
		words := strings.SplitAfter(reply.Text, " ")
		for i, word := range words {
			d := map[string]any{"content": word}
			if i == 0 {
				d["role"] = "assistant"
			}
			send(d, nil)
		}
	}
	send(map[string]any{}, finish(reply))
	if withUsage {
		// As OpenAI sends it: no choices, and the counts for the whole reply.
		write(map[string]any{"choices": []map[string]any{}, "usage": usage(reply)})
	}
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
}

func (f *Fake) embeddings(w http.ResponseWriter, r *http.Request) {
	model, inputs, dims, ok := f.embedRequest(w, r)
	if !ok {
		return
	}
	data := make([]map[string]any, len(inputs))
	for i, text := range inputs {
		data[i] = map[string]any{"object": "embedding", "index": i, "embedding": Embed(text, dims)}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list", "data": data, "model": model,
		"usage": map[string]int{"prompt_tokens": len(inputs), "total_tokens": len(inputs)},
	})
}

// embedRequest decodes an embeddings request, which has the same shape in
// both APIs, and returns its model, its texts and the vector length. When
// the request is bad, it answers with an error and reports false.
func (f *Fake) embedRequest(w http.ResponseWriter, r *http.Request) (string, []string, int, bool) {
	var req struct {
		Model string          `json:"model"`
		Input json.RawMessage `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		f.fail(w, http.StatusBadRequest, fmt.Errorf("fakellm: bad embeddings request: %w", err))
		return "", nil, 0, false
	}
	if !slices.Contains(f.script.Models, req.Model) {
		f.fail(w, http.StatusNotFound, fmt.Errorf("fakellm: embeddings for unknown model %q", req.Model))
		return "", nil, 0, false
	}
	var inputs []string
	if err := json.Unmarshal(req.Input, &inputs); err != nil {
		var one string
		if err := json.Unmarshal(req.Input, &one); err != nil {
			f.fail(w, http.StatusBadRequest, errors.New("fakellm: embeddings input must be a string or a list of strings"))
			return "", nil, 0, false
		}
		inputs = []string{one}
	}
	dims := f.script.EmbeddingDimensions
	if dims <= 0 {
		dims = 8
	}
	return req.Model, inputs, dims, true
}

// Embed returns the deterministic unit vector the fake serves for text.
func Embed(text string, dims int) []float64 {
	v := make([]float64, dims)
	var norm float64
	block := sha256.Sum256([]byte(text))
	for i := range v {
		if i > 0 && i%8 == 0 {
			block = sha256.Sum256(block[:])
		}
		u := binary.BigEndian.Uint32(block[(i%8)*4:])
		v[i] = float64(u)/math.MaxUint32*2 - 1
		norm += v[i] * v[i]
	}
	norm = math.Sqrt(norm)
	for i := range v {
		v[i] /= norm
	}
	return v
}

func (f *Fake) models(w http.ResponseWriter, _ *http.Request) {
	data := make([]map[string]any, len(f.script.Models))
	for i, m := range f.script.Models {
		data[i] = map[string]any{"id": m, "object": "model", "created": 0, "owned_by": "fakellm"}
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
