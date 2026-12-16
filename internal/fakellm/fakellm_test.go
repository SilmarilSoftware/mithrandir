package fakellm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const examplePath = "../../testdata/fakellm/draft-silent-comedy.json"

func start(t *testing.T, script Script) (*Fake, *httptest.Server) {
	t.Helper()
	f := New(script)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

// reply is a fully read HTTP response.
type reply struct {
	status int
	header http.Header
	body   []byte
}

func read(t *testing.T, resp *http.Response) reply {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{status: resp.StatusCode, header: resp.Header, body: b}
}

func post(t *testing.T, url string, body any) reply {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	return read(t, resp)
}

func decode(t *testing.T, r reply, into any) {
	t.Helper()
	if err := json.Unmarshal(r.body, into); err != nil {
		t.Fatalf("decode %q: %v", r.body, err)
	}
}

// postDecode posts body and decodes the JSON reply into into.
func postDecode(t *testing.T, url string, body, into any) {
	t.Helper()
	decode(t, post(t, url, body), into)
}

func chat(model, user string, stream bool) map[string]any {
	return map[string]any{
		"model":    model,
		"stream":   stream,
		"messages": []map[string]any{{"role": "system", "content": "be brief"}, {"role": "user", "content": user}},
	}
}

type completion struct {
	Object  string `json:"object"`
	Choices []struct {
		Message struct {
			Role      string  `json:"role"`
			Content   *string `json:"content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

func TestLoadScript(t *testing.T) {
	s, err := LoadFile(examplePath)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if len(s.Steps) != 3 || len(s.Models) != 2 || s.EmbeddingDimensions != 8 {
		t.Errorf("script = %+v", s)
	}

	bad := []struct{ name, json string }{
		{"not JSON", "{"},
		{"unknown field", `{"models":["m"],"stepz":[]}`},
		{"no models", `{"steps":[]}`},
		{"step with no reply", `{"models":["m"],"steps":[{"reply":{}}]}`},
		{"step with text and tool calls", `{"models":["m"],"steps":[{"reply":{"text":"a","toolCalls":[{"name":"x"}]}}]}`},
		{"empty fallback", `{"models":["m"],"steps":[],"fallback":{}}`},
		{"repeat without unordered", `{"models":["m"],"repeat":true,"steps":[]}`},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Load(strings.NewReader(tt.json)); err == nil {
				t.Error("Load succeeded, want an error")
			}
		})
	}
}

func TestChatFollowsTheScript(t *testing.T) {
	s, err := LoadFile(examplePath)
	if err != nil {
		t.Fatal(err)
	}
	f, srv := start(t, s)

	var c completion
	postDecode(t, srv.URL+"/v1/chat/completions", chat("fake-chat", "find silent comedies", false), &c)
	call := c.Choices[0].Message.ToolCalls
	if c.Object != "chat.completion" || c.Choices[0].FinishReason != "tool_calls" || len(call) != 1 || call[0].Function.Name != "search_library" {
		t.Fatalf("first reply = %+v", c)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(call[0].Function.Arguments), &args); err != nil || args["query"] != "silent comedy" {
		t.Errorf("tool arguments = %q (%v)", call[0].Function.Arguments, err)
	}

	postDecode(t, srv.URL+"/v1/chat/completions", chat("fake-chat", "tool result", false), &c)
	if c.Choices[0].Message.ToolCalls[0].Function.Name != "draft_proposal" {
		t.Fatalf("second reply = %+v", c)
	}

	c = completion{}
	postDecode(t, srv.URL+"/v1/chat/completions", chat("fake-chat", "tool result", false), &c)
	if msg := c.Choices[0].Message; msg.Content == nil || !strings.HasPrefix(*msg.Content, "I drafted") || c.Choices[0].FinishReason != "stop" {
		t.Fatalf("third reply = %+v", c)
	}

	if err := f.AssertDone(); err != nil {
		t.Errorf("AssertDone after the whole script: %v", err)
	}
	reqs := f.Requests()
	if len(reqs) != 3 || reqs[0].Model != "fake-chat" || len(reqs[0].Messages) != 2 ||
		reqs[0].Messages[0] != (RequestMessage{Role: "system", Text: "be brief"}) ||
		reqs[0].Messages[1] != (RequestMessage{Role: "user", Text: "find silent comedies"}) {
		t.Errorf("Requests = %+v", reqs)
	}
}

func TestFallbackAnswersAfterTheSteps(t *testing.T) {
	f, srv := start(t, Script{Models: []string{"m"}, Fallback: &Reply{Text: "no comment"}})
	for range 2 {
		var c completion
		postDecode(t, srv.URL+"/v1/chat/completions", chat("m", "anything", false), &c)
		if msg := c.Choices[0].Message; msg.Content == nil || *msg.Content != "no comment" {
			t.Fatalf("reply = %+v", c)
		}
	}
	if err := f.AssertDone(); err != nil {
		t.Errorf("AssertDone: %v", err)
	}
}

// sse reads a streamed response into its data payloads.
func sse(t *testing.T, r reply) []map[string]any {
	t.Helper()
	if ct := r.header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}
	var chunks []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(r.body))
	done := false
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		if line == "[DONE]" {
			done = true
			break
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("bad chunk %q: %v", line, err)
		}
		chunks = append(chunks, m)
	}
	if !done {
		t.Error("stream did not end with [DONE]")
	}
	return chunks
}

func delta(c map[string]any) (map[string]any, any) {
	choice := c["choices"].([]any)[0].(map[string]any)
	return choice["delta"].(map[string]any), choice["finish_reason"]
}

func TestChatStreams(t *testing.T) {
	_, srv := start(t, Script{Models: []string{"m"}, Steps: []Step{
		{Reply: Reply{Text: "three word reply"}},
		{Reply: Reply{ToolCalls: []ToolCall{{Name: "ask_user", Arguments: json.RawMessage(`{"question":"which decade?"}`)}}}},
	}})

	var text strings.Builder
	chunks := sse(t, post(t, srv.URL+"/v1/chat/completions", chat("m", "hi", true)))
	if len(chunks) < 3 {
		t.Fatalf("got %d chunks, want the text split over several", len(chunks))
	}
	for _, c := range chunks {
		d, _ := delta(c)
		if s, ok := d["content"].(string); ok {
			text.WriteString(s)
		}
	}
	if _, finish := delta(chunks[len(chunks)-1]); finish != "stop" || text.String() != "three word reply" {
		t.Errorf("streamed text = %q, finish %v", text.String(), finish)
	}

	chunks = sse(t, post(t, srv.URL+"/v1/chat/completions", chat("m", "hi", true)))
	var name, arguments string
	for _, c := range chunks {
		d, _ := delta(c)
		if tcs, ok := d["tool_calls"].([]any); ok {
			fn := tcs[0].(map[string]any)["function"].(map[string]any)
			name += fn["name"].(string)
			arguments += fn["arguments"].(string)
		}
	}
	if _, finish := delta(chunks[len(chunks)-1]); finish != "tool_calls" || name != "ask_user" || arguments != `{"question":"which decade?"}` {
		t.Errorf("streamed tool call = %q %q, finish %v", name, arguments, finish)
	}
}

func TestUnexpectedRequestsFail(t *testing.T) {
	tests := []struct {
		name    string
		step    Step
		model   string
		user    string
		wantErr string
	}{
		{"wrong model", Step{Expect: Expect{Model: "m"}, Reply: Reply{Text: "ok"}}, "other", "hi", `model "other"`},
		{"last user message", Step{Expect: Expect{LastUserContains: "noir"}, Reply: Reply{Text: "ok"}}, "m", "westerns please", `"noir"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, srv := start(t, Script{Models: []string{"m", "other"}, Steps: []Step{tt.step}})
			resp := post(t, srv.URL+"/v1/chat/completions", chat(tt.model, tt.user, false))
			if resp.status != http.StatusInternalServerError {
				t.Errorf("status = %d, want 500", resp.status)
			}
			err := f.AssertDone()
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), "step 1") {
				t.Errorf("AssertDone = %v, want it to name step 1 and %s", err, tt.wantErr)
			}
		})
	}

	t.Run("more requests than steps", func(t *testing.T) {
		f, srv := start(t, Script{Models: []string{"m"}, Steps: []Step{{Reply: Reply{Text: "only one"}}}})
		post(t, srv.URL+"/v1/chat/completions", chat("m", "a", false))
		resp := post(t, srv.URL+"/v1/chat/completions", chat("m", "b", false))
		if resp.status != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", resp.status)
		}
		if err := f.AssertDone(); err == nil || !strings.Contains(err.Error(), "no step left") {
			t.Errorf("AssertDone = %v, want a no-step-left error", err)
		}
	})

	t.Run("unused steps", func(t *testing.T) {
		f, _ := start(t, Script{Models: []string{"m"}, Steps: []Step{{Reply: Reply{Text: "never asked"}}}})
		if err := f.AssertDone(); err == nil || !strings.Contains(err.Error(), "1 of 1 steps unused") {
			t.Errorf("AssertDone = %v, want an unused-steps error", err)
		}
	})
}

func TestEmbeddings(t *testing.T) {
	_, srv := start(t, Script{Models: []string{"e"}, EmbeddingDimensions: 16})

	embed := func(input any) [][]float64 {
		t.Helper()
		var out struct {
			Data []struct {
				Index     int       `json:"index"`
				Embedding []float64 `json:"embedding"`
			} `json:"data"`
		}
		resp := post(t, srv.URL+"/v1/embeddings", map[string]any{"model": "e", "input": input})
		if resp.status != http.StatusOK {
			t.Fatalf("status = %d", resp.status)
		}
		decode(t, resp, &out)
		vecs := make([][]float64, len(out.Data))
		for i, d := range out.Data {
			vecs[i] = d.Embedding
		}
		return vecs
	}

	batch := embed([]string{"Metropolis", "Nosferatu", "Metropolis"})
	single := embed("Metropolis")
	if len(batch) != 3 || len(batch[0]) != 16 {
		t.Fatalf("got %d vectors of %d dims, want 3 of 16", len(batch), len(batch[0]))
	}
	if !equal(batch[0], batch[2]) || !equal(batch[0], single[0]) {
		t.Error("the same text gave different vectors")
	}
	if equal(batch[0], batch[1]) {
		t.Error("different texts gave the same vector")
	}
	var norm float64
	for _, x := range batch[0] {
		norm += x * x
	}
	if math.Abs(norm-1) > 1e-9 {
		t.Errorf("vector norm² = %v, want 1", norm)
	}

	resp := post(t, srv.URL+"/v1/embeddings", map[string]any{"model": "unknown", "input": "x"})
	if resp.status != http.StatusNotFound {
		t.Errorf("unknown model status = %d, want 404", resp.status)
	}
}

func equal(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestModels(t *testing.T) {
	_, srv := start(t, Script{Models: []string{"fake-chat", "fake-embed"}})
	resp, err := http.Get(srv.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	r := read(t, resp)
	var out struct {
		Object string `json:"object"`
		Data   []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decode(t, r, &out)
	if out.Object != "list" || len(out.Data) != 2 || out.Data[0].ID != "fake-chat" || out.Data[1].ID != "fake-embed" {
		t.Errorf("models = %+v", out)
	}
}

func TestUnorderedScriptAnswersWithTheFirstMatchingStep(t *testing.T) {
	f, srv := start(t, Script{
		Models:    []string{"m"},
		Unordered: true,
		Steps: []Step{
			{Expect: Expect{LastUserContains: "comedies"}, Reply: Reply{Text: "comedy one"}},
			{Expect: Expect{LastUserContains: "noir"}, Reply: Reply{Text: "noir"}},
			{Expect: Expect{LastUserContains: "comedies"}, Reply: Reply{Text: "comedy two"}},
		},
		Fallback: &Reply{Text: "no comment"},
	})
	answer := func(user string) string {
		t.Helper()
		var c completion
		postDecode(t, srv.URL+"/v1/chat/completions", chat("m", user, false), &c)
		if c.Choices[0].Message.Content == nil {
			t.Fatalf("reply to %q has no text: %+v", user, c)
		}
		return *c.Choices[0].Message.Content
	}
	// A request no step expects gets the fallback and uses up no step.
	for _, tt := range []struct{ user, want string }{
		{"westerns", "no comment"},
		{"silent comedies", "comedy one"},
		{"more comedies", "comedy two"},
		{"comedies again", "no comment"},
	} {
		if got := answer(tt.user); got != tt.want {
			t.Errorf("reply to %q = %q, want %q", tt.user, got, tt.want)
		}
	}
	if err := f.AssertDone(); err == nil || !strings.Contains(err.Error(), "1 of 3 steps unused") {
		t.Errorf("AssertDone = %v, want one unused step", err)
	}
	if got := answer("film noir"); got != "noir" {
		t.Errorf("reply to the noir request = %q", got)
	}
	if err := f.AssertDone(); err != nil {
		t.Errorf("AssertDone after every step: %v", err)
	}
}

func TestRepeatScriptAnswersEachTurnTheSameEveryTime(t *testing.T) {
	_, srv := start(t, Script{
		Models: []string{"m"}, Unordered: true, Repeat: true,
		Steps: []Step{
			{Expect: Expect{LastUserContains: "comedies"}, Reply: Reply{ToolCalls: []ToolCall{{Name: "search"}}}},
			{Expect: Expect{LastUserContains: "Title: silent comedies"}, Reply: Reply{Text: "Silent comedies"}},
			{Expect: Expect{LastUserContains: "comedies"}, Reply: Reply{Text: "Found three."}},
		},
		Fallback: &Reply{Text: "no comment"},
	})
	turn := func(user string, replies int) map[string]any {
		msgs := []map[string]any{{"role": "user", "content": "earlier"}, {"role": "assistant", "content": "earlier reply"}, {"role": "user", "content": user}}
		for range replies {
			msgs = append(msgs,
				map[string]any{"role": "assistant", "tool_calls": []map[string]any{{"id": "c", "type": "function", "function": map[string]any{"name": "search", "arguments": "{}"}}}},
				map[string]any{"role": "tool", "tool_call_id": "c", "content": "[]"})
		}
		return map[string]any{"model": "m", "messages": msgs}
	}
	answer := func(body map[string]any) string {
		t.Helper()
		var c completion
		postDecode(t, srv.URL+"/v1/chat/completions", body, &c)
		if m := c.Choices[0].Message; m.Content != nil {
			return *m.Content
		}
		return "call " + c.Choices[0].Message.ToolCalls[0].Function.Name
	}
	// Asked twice, as by two visitors at once, each turn answers alike;
	// the request naming the title step most closely takes it.
	for range 2 {
		for _, tt := range []struct {
			body map[string]any
			want string
		}{
			{turn("silent comedies", 0), "call search"},
			{chat("m", "Title: silent comedies", false), "Silent comedies"},
			{turn("silent comedies", 1), "Found three."},
			{turn("silent comedies", 2), "no comment"},
			{turn("westerns", 0), "no comment"},
		} {
			if got := answer(tt.body); got != tt.want {
				t.Errorf("reply = %q, want %q", got, tt.want)
			}
		}
	}
}

func TestUnorderedScriptFailsARequestNoStepMatches(t *testing.T) {
	f, srv := start(t, Script{Models: []string{"m"}, Unordered: true,
		Steps: []Step{{Expect: Expect{LastUserContains: "noir"}, Reply: Reply{Text: "ok"}}}})
	if resp := post(t, srv.URL+"/v1/chat/completions", chat("m", "westerns", false)); resp.status != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", resp.status)
	}
	if err := f.AssertDone(); err == nil || !strings.Contains(err.Error(), "no unused step matches") {
		t.Errorf("AssertDone = %v, want a no-match error", err)
	}
}
