package fakellm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

type ollamaReply struct {
	Model   string `json:"model"`
	Done    bool   `json:"done"`
	Message struct {
		Role      string `json:"role"`
		Content   string `json:"content"`
		ToolCalls []struct {
			Function struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"function"`
		} `json:"tool_calls"`
	} `json:"message"`
	PromptEvalCount int `json:"prompt_eval_count"`
	EvalCount       int `json:"eval_count"`
}

func TestOllamaChatFollowsTheScript(t *testing.T) {
	s, err := LoadFile(examplePath)
	if err != nil {
		t.Fatal(err)
	}
	f, srv := start(t, s)

	var r ollamaReply
	postDecode(t, srv.URL+"/api/chat", chat("fake-chat", "find silent comedies", false), &r)
	calls := r.Message.ToolCalls
	if !r.Done || len(calls) != 1 || calls[0].Function.Name != "search_library" || calls[0].Function.Arguments["query"] != "silent comedy" {
		t.Fatalf("first reply = %+v", r)
	}

	r = ollamaReply{}
	postDecode(t, srv.URL+"/api/chat", chat("fake-chat", "tool result", false), &r)
	if len(r.Message.ToolCalls) != 1 || r.Message.ToolCalls[0].Function.Name != "draft_proposal" {
		t.Fatalf("second reply = %+v", r)
	}

	r = ollamaReply{}
	postDecode(t, srv.URL+"/api/chat", chat("fake-chat", "tool result", false), &r)
	if !strings.HasPrefix(r.Message.Content, "I drafted") || r.PromptEvalCount == 0 || r.EvalCount == 0 {
		t.Fatalf("third reply = %+v", r)
	}
	if err := f.AssertDone(); err != nil {
		t.Errorf("AssertDone after the whole script: %v", err)
	}
}

func TestOllamaChatChecksTheScript(t *testing.T) {
	f, srv := start(t, Script{Models: []string{"m"}, Steps: []Step{
		{Expect: Expect{Model: "m"}, Reply: Reply{Text: "hi"}},
	}})
	if got := post(t, srv.URL+"/api/chat", chat("other", "hi", false)); got.status != 500 {
		t.Errorf("wrong model: status %d, want 500", got.status)
	}
	if err := f.AssertDone(); err == nil || !strings.Contains(err.Error(), `got model "other"`) {
		t.Errorf("AssertDone = %v, want the model mismatch", err)
	}
}

// ndjson reads a streamed Ollama reply into its lines.
func ndjson(t *testing.T, r reply) []ollamaReply {
	t.Helper()
	if ct := r.header.Get("Content-Type"); ct != "application/x-ndjson" {
		t.Fatalf("Content-Type = %q, want application/x-ndjson", ct)
	}
	var lines []ollamaReply
	sc := bufio.NewScanner(bytes.NewReader(r.body))
	for sc.Scan() {
		var l ollamaReply
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("bad line %q: %v", sc.Text(), err)
		}
		lines = append(lines, l)
	}
	return lines
}

func TestOllamaChatStreams(t *testing.T) {
	_, srv := start(t, Script{Models: []string{"m"}, Steps: []Step{
		{Reply: Reply{Text: "three word reply"}},
		{Reply: Reply{ToolCalls: []ToolCall{{Name: "ask_user"}}}},
	}})

	lines := ndjson(t, post(t, srv.URL+"/api/chat", chat("m", "hi", true)))
	var text strings.Builder
	for i, l := range lines {
		text.WriteString(l.Message.Content)
		if l.Done != (i == len(lines)-1) {
			t.Errorf("line %d done = %v", i, l.Done)
		}
	}
	if len(lines) != 4 || text.String() != "three word reply" || lines[3].EvalCount == 0 {
		t.Errorf("lines = %+v", lines)
	}

	lines = ndjson(t, post(t, srv.URL+"/api/chat", chat("m", "hi", true)))
	if len(lines) != 2 || len(lines[0].Message.ToolCalls) != 1 || lines[0].Message.ToolCalls[0].Function.Arguments == nil {
		t.Errorf("tool call lines = %+v", lines)
	}
}

func TestOllamaEmbed(t *testing.T) {
	_, srv := start(t, Script{Models: []string{"e"}, EmbeddingDimensions: 4})
	var r struct {
		Embeddings [][]float64 `json:"embeddings"`
	}
	postDecode(t, srv.URL+"/api/embed", map[string]any{"model": "e", "input": []string{"a", "b"}}, &r)
	if len(r.Embeddings) != 2 || len(r.Embeddings[0]) != 4 || r.Embeddings[1][0] != Embed("b", 4)[0] {
		t.Errorf("embeddings = %v", r.Embeddings)
	}
	postDecode(t, srv.URL+"/api/embed", map[string]any{"model": "e", "input": "a"}, &r)
	if len(r.Embeddings) != 1 {
		t.Errorf("single input: embeddings = %v", r.Embeddings)
	}
	if got := post(t, srv.URL+"/api/embed", map[string]any{"model": "nope", "input": "a"}); got.status != 404 {
		t.Errorf("unknown model: status %d, want 404", got.status)
	}
}

func TestOllamaTags(t *testing.T) {
	_, srv := start(t, Script{Models: []string{"a", "b"}})
	resp, err := srv.Client().Get(srv.URL + "/api/tags")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var r struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	if len(r.Models) != 2 || r.Models[0].Name != "a" || r.Models[1].Model != "b" {
		t.Errorf("tags = %+v", r.Models)
	}
}
