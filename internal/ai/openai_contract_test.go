package ai_test

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
)

// The OpenAI contract suite runs the OpenAI preset against recorded API
// responses in testdata/providers/openai. With
// MITHRANDIR_CONTRACT_OPENAI_KEY set it calls the live API instead, and with
// MITHRANDIR_CONTRACT_RECORD=1 as well it rewrites the recordings. Chat with
// OpenAI's own API goes through /v1/responses: its reasoning models refuse
// function tools on /v1/chat/completions.
const (
	envOpenAIKey   = "MITHRANDIR_CONTRACT_OPENAI_KEY"
	envOpenAIModel = "MITHRANDIR_CONTRACT_OPENAI_MODEL"

	recordedOpenAIModel = "gpt-6.3-astra"
	openAIBaseURL       = "https://api.openai.com/v1"
)

type openAITarget struct {
	provider *ai.Provider
	model    string
	replay   *replayer // nil against the live API
}

func (o openAITarget) sent() []map[string]any {
	if o.replay == nil {
		return nil
	}
	return o.replay.requests()
}

func newOpenAITarget(t *testing.T, key string) openAITarget {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "providers", "openai", strings.TrimPrefix(t.Name(), "TestContractOpenAI")+".json")
	cfg := ai.OpenAICompatibleConfig{Name: "openai", BaseURL: openAIBaseURL, APIKey: "test-key"}
	target := openAITarget{model: recordedOpenAIModel}
	if live := os.Getenv(envOpenAIKey); live != "" {
		cfg.APIKey = live
		if m := os.Getenv(envOpenAIModel); m != "" {
			target.model = m
		}
		if os.Getenv(envContractRecord) == "1" {
			cfg.HTTPClient = &http.Client{Transport: newLiveRecorder(t, path)}
		}
	} else {
		target.replay = newReplayer(t, path, "Authorization")
		cfg.HTTPClient = &http.Client{Transport: target.replay}
	}
	if key != "" {
		cfg.APIKey = key
	}
	p, err := ai.NewOpenAICompatible(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewOpenAICompatible: %v", err)
	}
	target.provider = p
	return target
}

func TestContractOpenAIChat(t *testing.T) {
	o := newOpenAITarget(t, "")
	m := o.provider.Model(o.model, ai.Capabilities{Tools: true, JSONSchema: true})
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
	if sent := o.sent(); sent != nil {
		if sent[0]["instructions"] != "You are terse." {
			t.Errorf("instructions = %v, want the system prompt", sent[0]["instructions"])
		}
		if sent[0]["store"] != false {
			t.Errorf("store = %v, want false: Mithrandir keeps the conversation itself", sent[0]["store"])
		}
	}
}

func TestContractOpenAIStream(t *testing.T) {
	o := newOpenAITarget(t, "")
	m := o.provider.Model(o.model, ai.Capabilities{Streaming: true})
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
	if o.replay != nil && len(chunks) < 2 {
		t.Errorf("got %d chunks, want the recording's several", len(chunks))
	}
	if resp.Usage.OutputTokens == 0 {
		t.Errorf("Usage = %+v, want the completed response's counts", resp.Usage)
	}
}

// TestContractOpenAITools is the model check's tool call, which failed with
// "Function tools with reasoning_effort are not supported" while it went to
// /v1/chat/completions. Reasoning is left to the model's default.
func TestContractOpenAITools(t *testing.T) {
	o := newOpenAITarget(t, "")
	m := o.provider.Model(o.model, ai.Capabilities{Tools: true, JSONSchema: true})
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
	if n := len(resp.Messages); n < 3 || len(resp.Messages[0].ToolCalls) == 0 || len(resp.Messages[1].ToolResults) == 0 ||
		resp.Messages[n-1].Role != ai.RoleAssistant {
		t.Errorf("Messages = %+v, want tool call, tool result, reply", resp.Messages)
	}
	if resp.Usage.OutputTokens == 0 {
		t.Errorf("Usage = %+v, want the rounds' counts", resp.Usage)
	}
	if sent := o.sent(); sent != nil {
		if len(sent) != 2 {
			t.Fatalf("sent %d requests, want 2", len(sent))
		}
		tools, _ := sent[0]["tools"].([]any)
		if len(tools) != 1 || tools[0].(map[string]any)["type"] != "function" || tools[0].(map[string]any)["name"] != "lookup_movie" {
			t.Errorf("tools = %v, want the function lookup_movie", sent[0]["tools"])
		}
		for i, body := range sent {
			for _, key := range []string{"reasoning", "reasoning_effort", "messages"} {
				if _, ok := body[key]; ok {
					t.Errorf("request %d has %q, want reasoning left to the model and a Responses API input", i+1, key)
				}
			}
		}
		if types := inputTypes(sent[1]); strings.Join(types, ",") != "message,function_call,function_call_output" {
			t.Errorf("second request input = %v, want the question, the call and its output", types)
		}
	}
}

// TestContractOpenAIToolsReturned hands the tool call back unrun, as a chat
// turn does, and sends it with its result on a second call.
func TestContractOpenAIToolsReturned(t *testing.T) {
	o := newOpenAITarget(t, "")
	m := o.provider.Model(o.model, ai.Capabilities{Tools: true, Streaming: true})
	lookup := ai.NewTool("lookup_movie", "Look up a movie in the library by title.", func(context.Context, movieQuery) (any, error) {
		t.Error("the tool ran; the caller runs it")
		return nil, nil
	})
	msgs := []ai.Message{{Role: ai.RoleUser, Text: "Use the lookup_movie tool to find who directed The General, then answer with the director's name."}}
	var streamed strings.Builder
	onText := func(c string) error { streamed.WriteString(c); return nil }
	first, err := m.Chat(context.Background(), ai.Request{Messages: msgs, Tools: []ai.Tool{lookup}, ReturnToolCalls: true, OnText: onText})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	reply := first.Messages[len(first.Messages)-1]
	if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].Name != "lookup_movie" || reply.ToolCalls[0].ID == "" {
		t.Fatalf("reply = %+v, want one lookup_movie call with its call ID", reply)
	}
	call := reply.ToolCalls[0]
	msgs = append(msgs, reply, ai.Message{Role: ai.RoleTool, ToolResults: []ai.ToolResult{{
		ID: call.ID, Name: call.Name, Output: []byte(`{"title":"The General","year":1926,"director":"Buster Keaton"}`),
	}}})
	second, err := m.Chat(context.Background(), ai.Request{Messages: msgs, Tools: []ai.Tool{lookup}, ReturnToolCalls: true, OnText: onText})
	if err != nil {
		t.Fatalf("second Chat: %v", err)
	}
	if !strings.Contains(second.Text, "Keaton") || !strings.Contains(streamed.String(), "Keaton") {
		t.Errorf("Text = %q, streamed %q; want the director from the tool result", second.Text, streamed.String())
	}
	if o.replay != nil {
		raw := o.replay.rawRequests()
		if !bytes.Contains(raw[1], []byte(`"call_id":"`+call.ID+`"`)) || !bytes.Contains(raw[1], []byte(`"type":"function_call_output"`)) {
			t.Errorf("second request = %s, want the call and its output under the call ID", raw[1])
		}
	}
}

func TestContractOpenAIStructured(t *testing.T) {
	o := newOpenAITarget(t, "")
	m := o.provider.Model(o.model, ai.Capabilities{Tools: true, JSONSchema: true})
	got, _, err := ai.Structured[film](context.Background(), m, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Give the title and release year of the 1999 film The Matrix."}},
	})
	if err != nil {
		t.Fatalf("Structured: %v", err)
	}
	if got.Year != 1999 || !strings.Contains(got.Title, "Matrix") {
		t.Errorf("got %+v, want The Matrix, 1999", got)
	}
	if sent := o.sent(); sent != nil {
		text, _ := sent[0]["text"].(map[string]any)
		format, _ := text["format"].(map[string]any)
		if format["type"] != "json_schema" || format["schema"] == nil || format["strict"] != true {
			t.Errorf("text.format = %v, want a strict JSON schema", text["format"])
		}
	}
}

func TestContractOpenAIBadKey(t *testing.T) {
	const key = "sk-not-a-real-key"
	o := newOpenAITarget(t, key)
	_, err := o.provider.Model(o.model, ai.Capabilities{Tools: true}).Chat(context.Background(), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Hello"}},
	})
	if err == nil {
		t.Fatal("Chat with a bad key succeeded")
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("error %q contains the key", err)
	}
	if k := ai.Classify(err); k != ai.FailureAuth {
		t.Errorf("Classify = %q, want auth", k)
	}
}

// inputTypes lists the type of each item of a Responses API request's input.
// An easy input message carries a role and no type.
func inputTypes(body map[string]any) []string {
	items, _ := body["input"].([]any)
	var out []string
	for _, it := range items {
		m, _ := it.(map[string]any)
		typ, _ := m["type"].(string)
		if typ == "" && m["role"] != nil {
			typ = "message"
		}
		out = append(out, typ)
	}
	return out
}
