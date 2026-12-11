package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
)

// recorder keeps the body of every request the provider sends to fakellm.
type recorder struct {
	mu     sync.Mutex
	bodies []map[string]any
}

func (r *recorder) chats() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]map[string]any(nil), r.bodies...)
}

// startFake starts fakellm with script and records the body of every
// request whose path ends in chatPath.
func startFake(t *testing.T, script fakellm.Script, chatPath string) (string, *recorder) {
	t.Helper()
	fake := fakellm.New(script)
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, chatPath) {
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			rec.mu.Lock()
			rec.bodies = append(rec.bodies, m)
			rec.mu.Unlock()
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		if err := fake.AssertDone(); err != nil {
			t.Error(err)
		}
	})
	return srv.URL, rec
}

// newProvider starts fakellm with script and returns an OpenAI-compatible
// provider for it.
func newProvider(t *testing.T, script fakellm.Script) (*ai.Provider, *recorder) {
	t.Helper()
	url, rec := startFake(t, script, "/chat/completions")
	p, err := ai.NewOpenAICompatible(context.Background(), ai.OpenAICompatibleConfig{Name: "fake", BaseURL: url + "/v1"})
	if err != nil {
		t.Fatal(err)
	}
	return p, rec
}

func step(lastUser string, reply fakellm.Reply) fakellm.Step {
	return fakellm.Step{Expect: fakellm.Expect{Model: "fake-chat", LastUserContains: lastUser}, Reply: reply}
}

var allCaps = ai.Capabilities{Tools: true, JSONSchema: true, Streaming: true, ContextTokens: 8192}

type searchInput struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

// toolMessages returns the tool-role messages of a recorded chat request.
func toolMessages(body map[string]any) []map[string]any {
	var out []map[string]any
	msgs, _ := body["messages"].([]any)
	for _, m := range msgs {
		if mm, ok := m.(map[string]any); ok && mm["role"] == "tool" {
			out = append(out, mm)
		}
	}
	return out
}

func TestChatRunsToolsAndReturnsTheirResultsToTheModel(t *testing.T) {
	p, rec := newProvider(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		step("silent comedies", fakellm.Reply{ToolCalls: []fakellm.ToolCall{
			{Name: "search_library", Arguments: json.RawMessage(`{"query":"silent comedy","limit":3}`)},
		}}),
		step("", fakellm.Reply{Text: "Found The General."}),
	}})
	var got searchInput
	search := ai.NewTool("search_library", "Search the library", func(_ context.Context, in searchInput) (any, error) {
		got = in
		return map[string]any{"items": []string{"The General"}}, nil
	})

	resp, err := p.Model("fake-chat", allCaps).Chat(context.Background(), ai.Request{
		System:   "You help with a movie library.",
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Find silent comedies"}},
		Tools:    []ai.Tool{search},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "Found The General." {
		t.Errorf("text = %q", resp.Text)
	}
	if got != (searchInput{Query: "silent comedy", Limit: 3}) {
		t.Errorf("tool input = %+v", got)
	}

	chats := rec.chats()
	if len(chats) != 2 {
		t.Fatalf("chat requests = %d, want 2", len(chats))
	}
	tools, _ := chats[0]["tools"].([]any)
	if len(tools) != 1 || !strings.Contains(mustJSON(t, tools[0]), `"query"`) {
		t.Errorf("first request tools = %s, want search_library with a generated schema", mustJSON(t, tools))
	}
	results := toolMessages(chats[1])
	if len(results) != 1 || !strings.Contains(mustJSON(t, results[0]), "The General") {
		t.Errorf("second request tool messages = %s", mustJSON(t, results))
	}

	var roles []ai.Role
	for _, m := range resp.Messages {
		roles = append(roles, m.Role)
	}
	if want := []ai.Role{ai.RoleAssistant, ai.RoleTool, ai.RoleAssistant}; !equalRoles(roles, want) {
		t.Errorf("added message roles = %v, want %v", roles, want)
	}
	if c := resp.Messages[0].ToolCalls; len(c) != 1 || c[0].Name != "search_library" {
		t.Errorf("tool calls = %+v", c)
	}
}

func TestToolErrorsComeBackAsToolResults(t *testing.T) {
	tests := []struct {
		name string
		fn   func(context.Context, searchInput) (any, error)
		args string
		want string
	}{
		{"error", func(context.Context, searchInput) (any, error) { return nil, errors.New("index not ready") }, `{"query":"x","limit":1}`, "index not ready"},
		{"panic", func(context.Context, searchInput) (any, error) { panic("boom") }, `{"query":"x","limit":1}`, "boom"},
		{"bad input", func(context.Context, searchInput) (any, error) { return "ok", nil }, `{"query":"x","limit":"ten"}`, "limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, rec := newProvider(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				step("", fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "search_library", Arguments: json.RawMessage(tt.args)}}}),
				step("", fakellm.Reply{Text: "Sorry, search failed."}),
			}})
			resp, err := p.Model("fake-chat", allCaps).Chat(context.Background(), ai.Request{
				Messages: []ai.Message{{Role: ai.RoleUser, Text: "search"}},
				Tools:    []ai.Tool{ai.NewTool("search_library", "Search", tt.fn)},
			})
			if err != nil {
				t.Fatalf("Chat failed instead of returning the tool error to the model: %v", err)
			}
			if resp.Text != "Sorry, search failed." {
				t.Errorf("text = %q", resp.Text)
			}
			chats := rec.chats()
			results := toolMessages(chats[len(chats)-1])
			if len(results) != 1 || !strings.Contains(mustJSON(t, results[0]), tt.want) {
				t.Errorf("tool messages = %s, want an error containing %q", mustJSON(t, results), tt.want)
			}
		})
	}
}

type draft struct {
	Title string   `json:"title"`
	Items []string `json:"items"`
}

func TestStructuredOutput(t *testing.T) {
	tests := []struct {
		name       string
		caps       ai.Capabilities
		wantSchema bool
	}{
		{"schema enforced by host", allCaps, true},
		{"schema in prompt", ai.Capabilities{Tools: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, rec := newProvider(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				step("Name this group", fakellm.Reply{Text: `{"title":"Silent Comedy Greats","items":["102","103"]}`}),
			}})
			got, _, err := ai.Structured[draft](context.Background(), p.Model("fake-chat", tt.caps), ai.Request{
				Messages: []ai.Message{{Role: ai.RoleUser, Text: "Name this group"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got.Title != "Silent Comedy Greats" || len(got.Items) != 2 {
				t.Errorf("draft = %+v", got)
			}
			body := mustJSON(t, rec.chats()[0])
			if has := strings.Contains(body, `"json_schema"`); has != tt.wantSchema {
				t.Errorf("request sends json_schema = %v, want %v: %s", has, tt.wantSchema, body)
			}
			if !strings.Contains(body, "title") {
				t.Errorf("request carries no schema for draft, in format or prompt: %s", body)
			}
		})
	}
}

func TestStructuredOutputThatDoesNotParseIsInvalidOutput(t *testing.T) {
	for _, caps := range []ai.Capabilities{allCaps, {Tools: true}} {
		p, _ := newProvider(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
			step("Name this group", fakellm.Reply{Text: "Sure! Here is a name: Silent Comedy Greats"}),
		}})
		_, _, err := ai.Structured[draft](context.Background(), p.Model("fake-chat", caps), ai.Request{
			Messages: []ai.Message{{Role: ai.RoleUser, Text: "Name this group"}},
		})
		if !errors.Is(err, ai.ErrInvalidOutput) {
			t.Errorf("schema enforced %v: err = %v, want ErrInvalidOutput", caps.JSONSchema, err)
		}
	}
}

func TestToolsAndStructuredOutputAreNotCombined(t *testing.T) {
	p, _ := newProvider(t, fakellm.Script{Models: []string{"fake-chat"}})
	tool := ai.NewTool("search_library", "Search", func(context.Context, searchInput) (any, error) { return nil, nil })
	_, _, err := ai.Structured[draft](context.Background(), p.Model("fake-chat", allCaps), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "x"}},
		Tools:    []ai.Tool{tool},
	})
	if !errors.Is(err, ai.ErrToolsWithSchema) {
		t.Errorf("err = %v, want ErrToolsWithSchema", err)
	}
}

func TestChatStreamsText(t *testing.T) {
	tests := []struct {
		name       string
		streaming  bool
		wantChunks int
	}{
		{"streaming model", true, 3},
		{"model without streaming", false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := newProvider(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				step("hello", fakellm.Reply{Text: "Hi there friend"}),
			}})
			var chunks []string
			resp, err := p.Model("fake-chat", ai.Capabilities{Streaming: tt.streaming}).Chat(context.Background(), ai.Request{
				Messages: []ai.Message{{Role: ai.RoleUser, Text: "hello"}},
				OnText:   func(c string) error { chunks = append(chunks, c); return nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(chunks, "") != "Hi there friend" || resp.Text != "Hi there friend" {
				t.Errorf("chunks = %q, text = %q", chunks, resp.Text)
			}
			if len(chunks) != tt.wantChunks {
				t.Errorf("got %d chunks, want %d", len(chunks), tt.wantChunks)
			}
		})
	}
}

func TestChatCarriesHistoryAcrossCalls(t *testing.T) {
	p, rec := newProvider(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		step("", fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "search_library", Arguments: json.RawMessage(`{"query":"a","limit":1}`)}}}),
		step("", fakellm.Reply{Text: "First."}),
		step("and again", fakellm.Reply{Text: "Second."}),
	}})
	m := p.Model("fake-chat", allCaps)
	tool := ai.NewTool("search_library", "Search", func(context.Context, searchInput) (any, error) { return []string{"A"}, nil })
	history := []ai.Message{{Role: ai.RoleUser, Text: "search"}}
	resp, err := m.Chat(context.Background(), ai.Request{Messages: history, Tools: []ai.Tool{tool}})
	if err != nil {
		t.Fatal(err)
	}
	history = append(append(history, resp.Messages...), ai.Message{Role: ai.RoleUser, Text: "and again"})
	if _, err := m.Chat(context.Background(), ai.Request{Messages: history, Tools: []ai.Tool{tool}}); err != nil {
		t.Fatal(err)
	}
	last := rec.chats()[2]
	if msgs, _ := last["messages"].([]any); len(msgs) != 5 {
		t.Errorf("third request has %d messages, want 5: %s", len(msgs), mustJSON(t, msgs))
	}
}

func TestChatReturnsToolCallsUnrunWhenAsked(t *testing.T) {
	p, rec := newProvider(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		step("", fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "search_library", Arguments: json.RawMessage(`{"query":"a","limit":1}`)}}}),
		step("", fakellm.Reply{Text: "Found A."}),
	}})
	m := p.Model("fake-chat", allCaps)
	ran := false
	tool := ai.NewTool("search_library", "Search", func(context.Context, searchInput) (any, error) { ran = true; return nil, nil })
	history := []ai.Message{{Role: ai.RoleUser, Text: "search"}}
	resp, err := m.Chat(context.Background(), ai.Request{Messages: history, Tools: []ai.Tool{tool}, ReturnToolCalls: true})
	if err != nil {
		t.Fatal(err)
	}
	if ran || len(rec.chats()) != 1 {
		t.Fatalf("tool ran = %v after %d requests; want the call handed back after one", ran, len(rec.chats()))
	}
	if len(resp.Messages) != 1 || resp.Messages[0].Role != ai.RoleAssistant || len(resp.Messages[0].ToolCalls) != 1 ||
		resp.Messages[0].ToolCalls[0].Name != "search_library" || resp.Messages[0].ToolCalls[0].ID == "" {
		t.Fatalf("messages = %+v, want one assistant message with the call", resp.Messages)
	}

	// The caller answers the call and asks again.
	call := resp.Messages[0].ToolCalls[0]
	history = append(history, resp.Messages[0], ai.Message{Role: ai.RoleTool, ToolResults: []ai.ToolResult{
		{ID: call.ID, Name: call.Name, Output: json.RawMessage(`{"items":["A"]}`)},
	}})
	resp, err = m.Chat(context.Background(), ai.Request{Messages: history, Tools: []ai.Tool{tool}, ReturnToolCalls: true})
	if err != nil || resp.Text != "Found A." {
		t.Fatalf("second call = %+v, %v", resp, err)
	}
	if results := toolMessages(rec.chats()[1]); len(results) != 1 || !strings.Contains(mustJSON(t, results[0]), `\"A\"`) {
		t.Errorf("second request tool messages = %s", mustJSON(t, results))
	}
}

func TestEmbed(t *testing.T) {
	p, _ := newProvider(t, fakellm.Script{Models: []string{"fake-embed"}, EmbeddingDimensions: 8})
	got, err := p.Embedder("fake-embed").Embed(context.Background(), []string{"The General", "Safety Last!"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d vectors, want 2", len(got))
	}
	for i, text := range []string{"The General", "Safety Last!"} {
		want := fakellm.Embed(text, 8)
		if len(got[i]) != len(want) {
			t.Fatalf("vector %d has %d dims, want %d", i, len(got[i]), len(want))
		}
		for j := range want {
			if d := float64(got[i][j]) - want[j]; d > 1e-6 || d < -1e-6 {
				t.Errorf("vector %d[%d] = %v, want %v", i, j, got[i][j], want[j])
			}
		}
	}
}

func TestEmbedUnknownModelFails(t *testing.T) {
	type embedders interface{ Embedder(string) ai.Embedder }
	for name, open := range map[string]func(url string) (embedders, error){
		"openai-compatible": func(url string) (embedders, error) {
			return ai.NewOpenAICompatible(context.Background(), ai.OpenAICompatibleConfig{Name: "fake", BaseURL: url + "/v1"})
		},
		"ollama": func(url string) (embedders, error) {
			return ai.NewOllama(context.Background(), ai.OllamaConfig{BaseURL: url})
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(fakellm.New(fakellm.Script{Models: []string{"fake-embed"}}))
			t.Cleanup(srv.Close)
			p, err := open(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.Embedder("nope").Embed(context.Background(), []string{"x"}); err == nil {
				t.Error("Embed with an unknown model succeeded")
			}
		})
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func equalRoles(a, b []ai.Role) bool {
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

// TestChatUsageCountsEveryToolRound checks that a call's usage is the sum
// over every model round of its tool loop, on each wired API, streamed or
// not.
func TestChatUsageCountsEveryToolRound(t *testing.T) {
	steps := func() []fakellm.Step {
		return []fakellm.Step{
			step("silent comedies", fakellm.Reply{
				ToolCalls: []fakellm.ToolCall{{Name: "search_library", Arguments: json.RawMessage(`{"query":"silent comedy","limit":3}`)}},
				Usage:     &fakellm.Usage{InputTokens: 100, OutputTokens: 10},
			}),
			step("", fakellm.Reply{Text: "Found The General.", Usage: &fakellm.Usage{InputTokens: 200, OutputTokens: 20}}),
		}
	}
	search := ai.NewTool("search_library", "Search the library", func(context.Context, searchInput) (any, error) {
		return map[string]any{"items": []string{"The General"}}, nil
	})
	for _, tt := range []struct {
		name   string
		model  func(t *testing.T, s fakellm.Script) ai.Model
		stream bool
	}{
		{"openai compatible", func(t *testing.T, s fakellm.Script) ai.Model {
			p, _ := newProvider(t, s)
			return p.Model("fake-chat", allCaps)
		}, false},
		{"openai compatible streamed", func(t *testing.T, s fakellm.Script) ai.Model {
			p, _ := newProvider(t, s)
			return p.Model("fake-chat", allCaps)
		}, true},
		{"ollama", func(t *testing.T, s fakellm.Script) ai.Model {
			p, _ := newOllama(t, s)
			return p.Model("fake-chat", allCaps)
		}, false},
		{"ollama streamed", func(t *testing.T, s fakellm.Script) ai.Model {
			p, _ := newOllama(t, s)
			return p.Model("fake-chat", allCaps)
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := tt.model(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: steps()})
			req := ai.Request{Messages: []ai.Message{{Role: ai.RoleUser, Text: "Find silent comedies"}}, Tools: []ai.Tool{search}}
			if tt.stream {
				req.OnText = func(string) error { return nil }
			}
			resp, err := m.Chat(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if want := (ai.Usage{InputTokens: 300, OutputTokens: 30}); resp.Usage != want {
				t.Errorf("usage = %+v, want %+v, the sum of both rounds", resp.Usage, want)
			}
		})
	}
}
