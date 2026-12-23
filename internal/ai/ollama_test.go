package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
)

// newOllama starts fakellm with script and returns an Ollama provider for it.
func newOllama(t *testing.T, script fakellm.Script) (*ai.OllamaProvider, *recorder) {
	t.Helper()
	url, rec := startFake(t, script, "/api/chat")
	p, err := ai.NewOllama(context.Background(), ai.OllamaConfig{BaseURL: url + "/"})
	if err != nil {
		t.Fatal(err)
	}
	return p, rec
}

func TestOllamaChatRunsTools(t *testing.T) {
	p, rec := newOllama(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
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
	if resp.Text != "Found The General." || got != (searchInput{Query: "silent comedy", Limit: 3}) {
		t.Errorf("text = %q, tool input = %+v", resp.Text, got)
	}
	if resp.Usage.InputTokens == 0 || resp.Usage.OutputTokens == 0 {
		t.Errorf("usage = %+v, want Ollama's token counts", resp.Usage)
	}
	chats := rec.chats()
	if len(chats) != 2 {
		t.Fatalf("chat requests = %d, want 2", len(chats))
	}
	if tools, _ := chats[0]["tools"].([]any); len(tools) != 1 || !strings.Contains(mustJSON(t, tools[0]), `"query"`) {
		t.Errorf("first request tools = %s, want search_library with a generated schema", mustJSON(t, chats[0]["tools"]))
	}
	if results := toolMessages(chats[1]); len(results) != 1 || !strings.Contains(mustJSON(t, results[0]), "The General") {
		t.Errorf("second request tool messages = %s", mustJSON(t, results))
	}
	var roles []ai.Role
	for _, m := range resp.Messages {
		roles = append(roles, m.Role)
	}
	if want := []ai.Role{ai.RoleAssistant, ai.RoleTool, ai.RoleAssistant}; !equalRoles(roles, want) {
		t.Errorf("added message roles = %v, want %v", roles, want)
	}
}

func TestOllamaToolErrorComesBackAsToolResult(t *testing.T) {
	p, rec := newOllama(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		step("", fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "search_library", Arguments: json.RawMessage(`{"query":"x","limit":1}`)}}}),
		step("", fakellm.Reply{Text: "Sorry, search failed."}),
	}})
	fail := ai.NewTool("search_library", "Search", func(context.Context, searchInput) (any, error) {
		return nil, errors.New("index not ready")
	})
	resp, err := p.Model("fake-chat", allCaps).Chat(context.Background(), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "search"}},
		Tools:    []ai.Tool{fail},
	})
	if err != nil {
		t.Fatalf("Chat failed instead of returning the tool error to the model: %v", err)
	}
	results := toolMessages(rec.chats()[1])
	if resp.Text != "Sorry, search failed." || len(results) != 1 || !strings.Contains(mustJSON(t, results[0]), "index not ready") {
		t.Errorf("text = %q, tool messages = %s", resp.Text, mustJSON(t, results))
	}
}

func TestOllamaStructuredOutputIsAskedForInThePrompt(t *testing.T) {
	p, rec := newOllama(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		step("Name this group", fakellm.Reply{Text: `{"title":"Silent Comedy Greats","items":["102","103"]}`}),
	}})
	m := p.Model("fake-chat", allCaps)
	if m.Capabilities().JSONSchema {
		t.Error("Ollama model reports JSONSchema, but the plugin cannot send a schema")
	}
	got, _, err := ai.Structured[draft](context.Background(), m, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Name this group"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Silent Comedy Greats" || len(got.Items) != 2 {
		t.Errorf("draft = %+v", got)
	}
	body := rec.chats()[0]
	if _, has := body["tools"]; has {
		t.Errorf("structured request sends tools: %s", mustJSON(t, body))
	}
	if !strings.Contains(mustJSON(t, body["messages"]), "items") {
		t.Errorf("request messages carry no schema for draft: %s", mustJSON(t, body))
	}
}

// Ollama runs a model at its own default window (4k under 24 GiB of VRAM)
// and silently cuts a longer prompt, so every request sets num_ctx to the
// window the prompts were sized for.
func TestOllamaSendsTheContextWindow(t *testing.T) {
	for _, tc := range []struct {
		name   string
		window int
		want   any // options.num_ctx in the request, nil for none
	}{
		{"configured window", 16384, float64(16384)},
		{"unknown window leaves Ollama's default", 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, rec := newOllama(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				step("silent comedies", fakellm.Reply{ToolCalls: []fakellm.ToolCall{
					{Name: "search_library", Arguments: json.RawMessage(`{"query":"silent comedy","limit":3}`)},
				}}),
				step("", fakellm.Reply{Text: "Found The General."}),
			}})
			search := ai.NewTool("search_library", "Search the library", func(context.Context, searchInput) (any, error) {
				return map[string]any{"items": []string{"The General"}}, nil
			})
			caps := allCaps
			caps.ContextTokens = tc.window
			if _, err := p.Model("fake-chat", caps).Chat(context.Background(), ai.Request{
				Messages: []ai.Message{{Role: ai.RoleUser, Text: "Find silent comedies"}},
				Tools:    []ai.Tool{search},
			}); err != nil {
				t.Fatal(err)
			}
			chats := rec.chats()
			if len(chats) != 2 {
				t.Fatalf("chat requests = %d, want 2", len(chats))
			}
			for i, body := range chats {
				opts, _ := body["options"].(map[string]any)
				if got := opts["num_ctx"]; got != tc.want {
					t.Errorf("request %d options.num_ctx = %v, want %v (body %s)", i, got, tc.want, mustJSON(t, body))
				}
			}
		})
	}
}

// A thinking model spends hundreds of tokens before a short answer unless
// the request turns its thinking off; every other request leaves the model
// its default.
func TestOllamaTurnsThinkingOffOnlyWhenAsked(t *testing.T) {
	for _, tc := range []struct {
		name       string
		noThinking bool
		window     int
		wantThink  any
		wantCtx    any
	}{
		{"off", true, 16384, false, float64(16384)},
		{"off with an unknown window", true, 0, false, nil},
		{"left to the model", false, 16384, nil, float64(16384)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, rec := newOllama(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				step("", fakellm.Reply{Text: "Keaton's Silents"}),
			}})
			caps := allCaps
			caps.ContextTokens = tc.window
			if _, err := p.Model("fake-chat", caps).Chat(context.Background(), ai.Request{
				Messages:   []ai.Message{{Role: ai.RoleUser, Text: "Title this"}},
				NoThinking: tc.noThinking,
			}); err != nil {
				t.Fatal(err)
			}
			body := rec.chats()[0]
			opts, _ := body["options"].(map[string]any)
			if body["think"] != tc.wantThink || opts["num_ctx"] != tc.wantCtx {
				t.Errorf("think = %v, num_ctx = %v, want %v and %v (body %s)",
					body["think"], opts["num_ctx"], tc.wantThink, tc.wantCtx, mustJSON(t, body))
			}
		})
	}
}

func TestOllamaRefusesToolsWithStructuredOutput(t *testing.T) {
	p, _ := newOllama(t, fakellm.Script{Models: []string{"fake-chat"}})
	tool := ai.NewTool("search_library", "Search", func(context.Context, searchInput) (any, error) { return nil, nil })
	_, _, err := ai.Structured[draft](context.Background(), p.Model("fake-chat", allCaps), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "x"}},
		Tools:    []ai.Tool{tool},
	})
	if !errors.Is(err, ai.ErrToolsWithSchema) {
		t.Errorf("err = %v, want ErrToolsWithSchema", err)
	}
}

func TestOllamaStreamsText(t *testing.T) {
	p, _ := newOllama(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		step("hello", fakellm.Reply{Text: "Hi there friend"}),
	}})
	var chunks []string
	resp, err := p.Model("fake-chat", ai.Capabilities{Streaming: true}).Chat(context.Background(), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "hello"}},
		OnText:   func(c string) error { chunks = append(chunks, c); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 3 || strings.Join(chunks, "") != "Hi there friend" || resp.Text != "Hi there friend" {
		t.Errorf("chunks = %q, text = %q", chunks, resp.Text)
	}
}

func TestOllamaEmbed(t *testing.T) {
	p, _ := newOllama(t, fakellm.Script{Models: []string{"fake-embed"}, EmbeddingDimensions: 8})
	for _, texts := range [][]string{{"The General"}, {"The General", "Safety Last!"}} {
		got, err := p.Embedder("fake-embed").Embed(context.Background(), texts)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(texts) {
			t.Fatalf("got %d vectors for %d texts", len(got), len(texts))
		}
		for i, text := range texts {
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
}

func TestOllamaSendsOnlyTheConfiguredKey(t *testing.T) {
	t.Setenv("OLLAMA_API_KEY", "from-the-environment")
	tests := []struct {
		name, key, want string
	}{
		{"no key", "", "Bearer"},
		{"configured key", "secret", "Bearer secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakellm.New(fakellm.Script{Models: []string{"fake-embed"}})
			var got string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Get("Authorization")
				fake.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			p, err := ai.NewOllama(context.Background(), ai.OllamaConfig{BaseURL: srv.URL, APIKey: tt.key})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.Embedder("fake-embed").Embed(context.Background(), []string{"x"}); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("Authorization = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNewOllamaNeedsBaseURL(t *testing.T) {
	if _, err := ai.NewOllama(context.Background(), ai.OllamaConfig{}); err == nil {
		t.Error("NewOllama without a base URL succeeded")
	}
}
