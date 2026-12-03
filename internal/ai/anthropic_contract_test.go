package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
)

// The Anthropic contract suite runs the provider against recorded Anthropic
// API responses in testdata/providers/anthropic on every test run. With
// MITHRANDIR_CONTRACT_ANTHROPIC_KEY set it calls the live API instead, and
// with MITHRANDIR_CONTRACT_RECORD=1 as well it rewrites the recordings. The
// assertions hold for any reasonable model reply, so the same checks run in
// both modes. `make contract-providers` runs only the contract suites.
const (
	envAnthropicKey   = "MITHRANDIR_CONTRACT_ANTHROPIC_KEY"
	envAnthropicModel = "MITHRANDIR_CONTRACT_ANTHROPIC_MODEL"
	envContractRecord = "MITHRANDIR_CONTRACT_RECORD"

	recordedAnthropicModel = "claude-haiku-4-5"
)

type anthropicTarget struct {
	provider *ai.Provider
	model    string
	// replay is nil against the live API.
	replay *replayer
}

// sent returns the request bodies the provider sent, or nil when live.
func (a anthropicTarget) sent() []map[string]any {
	if a.replay == nil {
		return nil
	}
	return a.replay.requests()
}

// newAnthropicTarget points the provider at the recording for the running
// test, or at the live API when a key is set. key overrides the live key,
// for the authentication test.
func newAnthropicTarget(t *testing.T, key string) anthropicTarget {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "providers", "anthropic", strings.TrimPrefix(t.Name(), "TestContractAnthropic")+".json")
	cfg := ai.AnthropicConfig{APIKey: "test-key"}
	target := anthropicTarget{model: recordedAnthropicModel}
	if live := os.Getenv(envAnthropicKey); live != "" {
		cfg.APIKey = live
		if m := os.Getenv(envAnthropicModel); m != "" {
			target.model = m
		}
		if os.Getenv(envContractRecord) == "1" {
			cfg.HTTPClient = &http.Client{Transport: newLiveRecorder(t, path)}
		}
	} else {
		target.replay = newReplayer(t, path, "X-Api-Key")
		cfg.HTTPClient = &http.Client{Transport: target.replay}
	}
	if key != "" {
		cfg.APIKey = key
	}
	p, err := ai.NewAnthropic(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewAnthropic: %v", err)
	}
	target.provider = p
	return target
}

func TestContractAnthropicChat(t *testing.T) {
	a := newAnthropicTarget(t, "")
	m := a.provider.Model(a.model, ai.Capabilities{Tools: true, JSONSchema: true})
	resp, err := m.Chat(context.Background(), ai.Request{
		System:   "You are terse.",
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Reply with exactly the word pong and nothing else."}},
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if !strings.Contains(strings.ToLower(resp.Text), "pong") {
		t.Errorf("Text = %q, want it to contain pong", resp.Text)
	}
	if resp.Usage.InputTokens == 0 || resp.Usage.OutputTokens == 0 {
		t.Errorf("Usage = %+v, want both counts", resp.Usage)
	}
	if len(resp.Messages) != 1 || resp.Messages[0].Role != ai.RoleAssistant || resp.Messages[0].Text != resp.Text {
		t.Errorf("Messages = %+v, want the one assistant reply", resp.Messages)
	}
	if sent := a.sent(); sent != nil {
		body := sent[0]
		if body["model"] != a.model {
			t.Errorf("model = %v, want %s", body["model"], a.model)
		}
		if body["max_tokens"] == nil {
			t.Error("request has no max_tokens, which the API requires")
		}
		sys, _ := body["system"].([]any)
		if len(sys) != 1 || sys[0].(map[string]any)["text"] != "You are terse." {
			t.Errorf("system = %v, want the system prompt", body["system"])
		}
		checkCacheMarked(t, body)
	}
}

// checkCacheMarked checks that a request asks Anthropic to cache its prompt:
// a breakpoint on the last block of the fixed prefix (the system prompt, or
// the tools when there is none), and the top-level cache_control only on a
// request with tools, whose messages the next tool round resends.
func checkCacheMarked(t *testing.T, body map[string]any) {
	t.Helper()
	want := map[string]any{"type": "ephemeral"}
	if tools, _ := body["tools"].([]any); len(tools) > 0 {
		if !reflect.DeepEqual(body["cache_control"], want) {
			t.Errorf("cache_control = %v, want %v on a request with tools", body["cache_control"], want)
		}
	} else if body["cache_control"] != nil {
		t.Errorf("cache_control = %v, want none on a request without tools", body["cache_control"])
	}
	prefix, _ := body["system"].([]any)
	if len(prefix) == 0 {
		prefix, _ = body["tools"].([]any)
	}
	if len(prefix) == 0 {
		return
	}
	if last, _ := prefix[len(prefix)-1].(map[string]any); !reflect.DeepEqual(last["cache_control"], want) {
		t.Errorf("last block of the fixed prefix = %v, want cache_control %v", last, want)
	}
}

// checkSamePrefix checks that every request sent the tools and the system
// prompt byte for byte as the first did, so each can read the first's cache.
func checkSamePrefix(t *testing.T, bodies [][]byte) {
	t.Helper()
	var first map[string]json.RawMessage
	for i, b := range bodies {
		var body map[string]json.RawMessage
		if err := json.Unmarshal(b, &body); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		if i == 0 {
			first = body
			continue
		}
		for _, key := range []string{"tools", "system"} {
			if !bytes.Equal(body[key], first[key]) {
				t.Errorf("request %d %s = %s, want the first request's %s", i, key, body[key], first[key])
			}
		}
	}
}

func TestContractAnthropicStream(t *testing.T) {
	a := newAnthropicTarget(t, "")
	m := a.provider.Model(a.model, ai.Capabilities{Streaming: true})
	var chunks []string
	resp, err := m.Chat(context.Background(), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Count from 1 to 5, separated by spaces, and nothing else."}},
		OnText:   func(c string) error { chunks = append(chunks, c); return nil },
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if got := strings.Join(chunks, ""); got != resp.Text {
		t.Errorf("streamed %q, reply %q; want the same text", got, resp.Text)
	}
	if !strings.Contains(resp.Text, "1") || !strings.Contains(resp.Text, "5") {
		t.Errorf("Text = %q, want 1 to 5", resp.Text)
	}
	if sent := a.sent(); sent != nil {
		if sent[0]["stream"] != true {
			t.Errorf("stream = %v, want true", sent[0]["stream"])
		}
		if len(chunks) < 2 {
			t.Errorf("got %d chunks, want the recording's several", len(chunks))
		}
	}
}

type movieQuery struct {
	Title string `json:"title"`
}

func TestContractAnthropicTools(t *testing.T) {
	a := newAnthropicTarget(t, "")
	m := a.provider.Model(a.model, ai.Capabilities{Tools: true, JSONSchema: true})
	var asked []string
	lookup := ai.NewTool("lookup_movie", "Look up a movie in the library by title.", func(_ context.Context, in movieQuery) (any, error) {
		asked = append(asked, in.Title)
		return map[string]any{"title": "The General", "year": 1926, "director": "Buster Keaton"}, nil
	})
	resp, err := m.Chat(context.Background(), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Use the lookup_movie tool to find who directed The General, then answer with the director's name."}},
		Tools:    []ai.Tool{lookup},
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if len(asked) == 0 || !strings.Contains(strings.ToLower(asked[0]), "general") {
		t.Fatalf("tool asked for %q, want The General", asked)
	}
	if !strings.Contains(resp.Text, "Keaton") {
		t.Errorf("Text = %q, want the director from the tool result", resp.Text)
	}
	if n := len(resp.Messages); n < 3 ||
		len(resp.Messages[0].ToolCalls) == 0 ||
		len(resp.Messages[1].ToolResults) == 0 ||
		resp.Messages[n-1].Role != ai.RoleAssistant {
		t.Errorf("Messages = %+v, want tool call, tool result, reply", resp.Messages)
	}
	if sent := a.sent(); sent != nil {
		if len(sent) != 2 {
			t.Fatalf("sent %d requests, want 2", len(sent))
		}
		tools, _ := sent[0]["tools"].([]any)
		if len(tools) != 1 || tools[0].(map[string]any)["name"] != "lookup_movie" {
			t.Errorf("tools = %v, want lookup_movie", sent[0]["tools"])
		}
		checkCacheMarked(t, sent[1])
		msgs, _ := sent[1]["messages"].([]any)
		last, _ := msgs[len(msgs)-1].(map[string]any)
		content, _ := last["content"].([]any)
		if last["role"] != "user" || len(content) == 0 || content[0].(map[string]any)["type"] != "tool_result" {
			t.Errorf("last message = %v, want a user turn with the tool result", last)
		}
	}
}

// feelGoodCards are search_library item cards in the chat format: alias,
// title (year), then details.
var feelGoodCards = []struct {
	alias int
	title string
	card  string
}{
	{8, "Ponyo", "8 | Ponyo (2008) | genres: Animation, Family, Fantasy | directors: Hayao Miyazaki"},
	{12, "My Neighbor Totoro", "12 | My Neighbor Totoro (1988) | genres: Animation, Family, Fantasy | directors: Hayao Miyazaki"},
	{13, "Kiki's Delivery Service", "13 | Kiki's Delivery Service (1989) | genres: Animation, Family, Fantasy | directors: Hayao Miyazaki"},
	{21, "Paddington 2", "21 | Paddington 2 (2017) | genres: Comedy, Family, Adventure | directors: Paul King"},
}

// TestContractAnthropicChatTitles runs the chat system prompt and the
// search_library tool against Anthropic: the reply names films by title and
// never shows the item aliases from the tool result.
func TestContractAnthropicChatTitles(t *testing.T) {
	a := newAnthropicTarget(t, "")
	m := a.provider.Model(a.model, ai.Capabilities{Tools: true, JSONSchema: true})
	lines := make([]string, len(feelGoodCards))
	for i, c := range feelGoodCards {
		lines[i] = c.card
	}
	search := chat.SearchLibrary()
	searched := 0
	tool := ai.NewTool(search.Name, search.Description, func(_ context.Context, _ chat.SearchInput) (any, error) {
		searched++
		return chat.SearchResult{Cards: strings.Join(lines, "\n")}, nil
	})
	resp, err := m.Chat(context.Background(), ai.Request{
		System:   chat.SystemPrompt,
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Find me some happy, feel-good movies."}},
		Tools:    []ai.Tool{tool},
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if searched == 0 {
		t.Fatalf("the model never searched; reply %q", resp.Text)
	}
	named := 0
	for _, c := range feelGoodCards {
		if strings.Contains(resp.Text, c.title) {
			named++
		}
		for _, alias := range []string{fmt.Sprintf("(%d)", c.alias), fmt.Sprintf("#%d", c.alias), fmt.Sprintf("alias %d", c.alias)} {
			if strings.Contains(resp.Text, alias) {
				t.Errorf("reply shows the alias %s: %q", alias, resp.Text)
			}
		}
	}
	if named < 2 {
		t.Errorf("reply names %d of the films by title, want at least 2: %q", named, resp.Text)
	}
	if sent := a.sent(); sent != nil {
		sys, _ := sent[0]["system"].([]any)
		if len(sys) != 1 || sys[0].(map[string]any)["text"] != chat.SystemPrompt {
			t.Errorf("system = %v, want the chat system prompt", sent[0]["system"])
		}
		if len(sent) < 2 {
			t.Fatalf("sent %d requests, want a tool round and a reply", len(sent))
		}
		for _, body := range sent {
			checkCacheMarked(t, body)
		}
		checkSamePrefix(t, a.replay.rawRequests())
	}
}

type film struct {
	Title string `json:"title"`
	Year  int    `json:"year"`
}

// TestContractAnthropicStructured uses Anthropic's native structured output.
func TestContractAnthropicStructured(t *testing.T) {
	a := newAnthropicTarget(t, "")
	m := a.provider.Model(a.model, ai.Capabilities{Tools: true, JSONSchema: true})
	got, _, err := ai.Structured[film](context.Background(), m, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Give the title and release year of the 1999 film The Matrix."}},
	})
	if err != nil {
		t.Fatalf("Structured: %v", err)
	}
	if got.Year != 1999 || !strings.Contains(got.Title, "Matrix") {
		t.Errorf("got %+v, want The Matrix, 1999", got)
	}
	if sent := a.sent(); sent != nil {
		oc, _ := sent[0]["output_config"].(map[string]any)
		format, _ := oc["format"].(map[string]any)
		if format["schema"] == nil {
			t.Errorf("output_config = %v, want a JSON schema", sent[0]["output_config"])
		}
		checkCacheMarked(t, sent[0])
	}
}

// cacheSystem is a categorize-style system prompt over 4,096 tokens, the
// largest minimum any Claude model has for caching a prompt.
var cacheSystem = func() string {
	var b strings.Builder
	b.WriteString("You sort films into a library's collections. Name the one collection from the list below that the user's film belongs in, and give the film's release year.\n\nCollections:\n")
	for i := 1; i <= 250; i++ {
		fmt.Fprintf(&b, "%d. Collection %d: films that share a director, a studio, a series or a theme.\n", i, i)
	}
	return b.String()
}()

type sorted struct {
	Collection int `json:"collection"`
	Year       int `json:"year"`
}

// TestContractAnthropicPromptCache makes two categorize-style calls with the
// same long system prompt: the first writes it to the cache, the second
// reads it back, and usage and price count both.
func TestContractAnthropicPromptCache(t *testing.T) {
	a := newAnthropicTarget(t, "")
	m := a.provider.Model(a.model, ai.Capabilities{JSONSchema: true})
	var usage []ai.Usage
	for _, film := range []string{"Sherlock Jr. (1924)", "Steamboat Bill, Jr. (1928)"} {
		_, resp, err := ai.Structured[sorted](context.Background(), m, ai.Request{
			System:   cacheSystem,
			Messages: []ai.Message{{Role: ai.RoleUser, Text: "Film: " + film}},
		})
		if err != nil {
			t.Fatalf("Structured: %v", err)
		}
		usage = append(usage, resp.Usage)
	}
	first, second := usage[0], usage[1]
	if first.CacheWriteTokens+first.CacheReadTokens == 0 {
		t.Errorf("first call usage = %+v, want the prompt written to the cache", first)
	}
	if second.CacheReadTokens == 0 {
		t.Errorf("second call usage = %+v, want the prompt read from the cache", second)
	}
	for _, u := range usage {
		if u.InputTokens < u.CacheReadTokens+u.CacheWriteTokens {
			t.Errorf("usage = %+v, want input tokens to include the cached ones", u)
		}
	}
	price := ai.Price{Input: 1, Output: 5}
	if got, full := price.UsageCost(second), price.Cost(second.InputTokens, second.OutputTokens); got >= full {
		t.Errorf("second call cost %v, want less than %v uncached", got, full)
	}
	if sent := a.sent(); sent != nil {
		for _, body := range sent {
			checkCacheMarked(t, body)
		}
		checkSamePrefix(t, a.replay.rawRequests())
	}
}

// TestContractAnthropicStructuredPrompt covers a model configured without
// JSONSchema: the schema goes in the prompt and the reply is parsed.
func TestContractAnthropicStructuredPrompt(t *testing.T) {
	a := newAnthropicTarget(t, "")
	m := a.provider.Model(a.model, ai.Capabilities{})
	got, _, err := ai.Structured[film](context.Background(), m, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Give the title and release year of the 1999 film The Matrix."}},
	})
	if err != nil {
		t.Fatalf("Structured: %v", err)
	}
	if got.Year != 1999 || !strings.Contains(got.Title, "Matrix") {
		t.Errorf("got %+v, want The Matrix, 1999", got)
	}
	if sent := a.sent(); sent != nil {
		if sent[0]["output_config"] != nil {
			t.Errorf("output_config = %v, want none", sent[0]["output_config"])
		}
	}
}

func TestContractAnthropicBadKey(t *testing.T) {
	const key = "sk-ant-not-a-real-key"
	a := newAnthropicTarget(t, key)
	_, err := a.provider.Model(a.model, ai.Capabilities{}).Chat(context.Background(), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Hello"}},
	})
	if err == nil {
		t.Fatal("Chat with a bad key succeeded")
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("error %q contains the key", err)
	}
}

func TestNewAnthropicNeedsKey(t *testing.T) {
	if _, err := ai.NewAnthropic(context.Background(), ai.AnthropicConfig{}); err == nil {
		t.Error("NewAnthropic without a key succeeded")
	}
}

func TestAnthropicEmbedIsUnsupported(t *testing.T) {
	p, err := ai.NewAnthropic(context.Background(), ai.AnthropicConfig{APIKey: "test-key", BaseURL: "http://127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Embedder("any").Embed(context.Background(), []string{"x"}); !errors.Is(err, ai.ErrEmbeddingsUnsupported) {
		t.Errorf("Embed error = %v, want ErrEmbeddingsUnsupported", err)
	}
}
