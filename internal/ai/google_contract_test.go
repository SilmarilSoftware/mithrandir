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

// The Google contract suite runs the provider against recorded Gemini API
// responses in testdata/providers/google. With
// MITHRANDIR_CONTRACT_GOOGLE_KEY set it calls the live API instead, and with
// MITHRANDIR_CONTRACT_RECORD=1 as well it rewrites the recordings.
const (
	envGoogleKey   = "MITHRANDIR_CONTRACT_GOOGLE_KEY"
	envGoogleModel = "MITHRANDIR_CONTRACT_GOOGLE_MODEL"

	recordedGoogleModel = "gemini-3.5-flash-lite"
	recordedGoogleEmbed = "gemini-embedding-001"
)

type googleTarget struct {
	provider *ai.Provider
	model    string
	replay   *replayer // nil against the live API
}

func (g googleTarget) sent() []map[string]any {
	if g.replay == nil {
		return nil
	}
	return g.replay.requests()
}

func newGoogleTarget(t *testing.T, key string) googleTarget {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "providers", "google", strings.TrimPrefix(t.Name(), "TestContractGoogle")+".json")
	cfg := ai.GoogleConfig{APIKey: "test-key"}
	target := googleTarget{model: recordedGoogleModel}
	if live := os.Getenv(envGoogleKey); live != "" {
		cfg.APIKey = live
		if m := os.Getenv(envGoogleModel); m != "" {
			target.model = m
		}
		if os.Getenv(envContractRecord) == "1" {
			cfg.HTTPClient = &http.Client{Transport: newLiveRecorder(t, path)}
		}
	} else {
		target.replay = newReplayer(t, path, "X-Goog-Api-Key")
		cfg.HTTPClient = &http.Client{Transport: target.replay}
	}
	if key != "" {
		cfg.APIKey = key
	}
	p, err := ai.NewGoogle(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewGoogle: %v", err)
	}
	target.provider = p
	return target
}

func TestContractGoogleChat(t *testing.T) {
	g := newGoogleTarget(t, "")
	m := g.provider.Model(g.model, ai.Capabilities{Tools: true, JSONSchema: true})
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
	if sent := g.sent(); sent != nil {
		sys, _ := sent[0]["systemInstruction"].(map[string]any)
		parts, _ := sys["parts"].([]any)
		if len(parts) != 1 || parts[0].(map[string]any)["text"] != "You are terse." {
			t.Errorf("systemInstruction = %v, want the system prompt", sent[0]["systemInstruction"])
		}
		// The recording thinks before it answers: thinking is billed as
		// output, so it counts.
		if resp.Usage.OutputTokens < 10 {
			t.Errorf("OutputTokens = %d, want the reply and the thinking", resp.Usage.OutputTokens)
		}
	}
}

func TestContractGoogleStream(t *testing.T) {
	g := newGoogleTarget(t, "")
	m := g.provider.Model(g.model, ai.Capabilities{Streaming: true})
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
	if g.replay != nil && len(chunks) < 2 {
		t.Errorf("got %d chunks, want the recording's several", len(chunks))
	}
}

func TestContractGoogleTools(t *testing.T) {
	g := newGoogleTarget(t, "")
	m := g.provider.Model(g.model, ai.Capabilities{Tools: true, JSONSchema: true})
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
	if sent := g.sent(); sent != nil {
		if len(sent) != 2 {
			t.Fatalf("sent %d requests, want 2", len(sent))
		}
		tools, _ := sent[0]["tools"].([]any)
		decls, _ := tools[0].(map[string]any)["functionDeclarations"].([]any)
		if len(decls) != 1 || decls[0].(map[string]any)["name"] != "lookup_movie" {
			t.Errorf("tools = %v, want lookup_movie", sent[0]["tools"])
		}
	}
}

// TestContractGoogleToolSignature hands the tool call back unrun, as a chat
// turn does, and sends it with its result on a second call. Gemini refuses a
// function call without the thought signature it came with.
func TestContractGoogleToolSignature(t *testing.T) {
	g := newGoogleTarget(t, "")
	m := g.provider.Model(g.model, ai.Capabilities{Tools: true})
	lookup := ai.NewTool("lookup_movie", "Look up a movie in the library by title.", func(context.Context, movieQuery) (any, error) {
		t.Error("the tool ran; the caller runs it")
		return nil, nil
	})
	msgs := []ai.Message{{Role: ai.RoleUser, Text: "Use the lookup_movie tool to find who directed The General, then answer with the director's name."}}
	first, err := m.Chat(context.Background(), ai.Request{Messages: msgs, Tools: []ai.Tool{lookup}, ReturnToolCalls: true})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	reply := first.Messages[len(first.Messages)-1]
	if len(reply.ToolCalls) != 1 || len(reply.ToolCalls[0].Signature) == 0 {
		t.Fatalf("reply = %+v, want one tool call with a signature", reply)
	}
	call := reply.ToolCalls[0]
	msgs = append(msgs, reply, ai.Message{Role: ai.RoleTool, ToolResults: []ai.ToolResult{{
		ID: call.ID, Name: call.Name, Output: []byte(`{"title":"The General","year":1926,"director":"Buster Keaton"}`),
	}}})
	second, err := m.Chat(context.Background(), ai.Request{Messages: msgs, Tools: []ai.Tool{lookup}, ReturnToolCalls: true})
	if err != nil {
		t.Fatalf("second Chat: %v", err)
	}
	if !strings.Contains(second.Text, "Keaton") {
		t.Errorf("Text = %q, want the director from the tool result", second.Text)
	}
	if g.replay != nil {
		if raw := g.replay.rawRequests(); !bytes.Contains(raw[1], []byte(`"thoughtSignature"`)) {
			t.Errorf("second request = %s, want the call's thought signature", raw[1])
		}
	}
}

func TestContractGoogleStructured(t *testing.T) {
	g := newGoogleTarget(t, "")
	m := g.provider.Model(g.model, ai.Capabilities{Tools: true, JSONSchema: true})
	got, _, err := ai.Structured[film](context.Background(), m, ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Give the title and release year of the 1999 film The Matrix."}},
	})
	if err != nil {
		t.Fatalf("Structured: %v", err)
	}
	if got.Year != 1999 || !strings.Contains(got.Title, "Matrix") {
		t.Errorf("got %+v, want The Matrix, 1999", got)
	}
	if sent := g.sent(); sent != nil {
		cfg, _ := sent[0]["generationConfig"].(map[string]any)
		if cfg["responseMimeType"] != "application/json" || (cfg["responseSchema"] == nil && cfg["responseJsonSchema"] == nil) {
			t.Errorf("generationConfig = %v, want a JSON schema", cfg)
		}
	}
}

func TestContractGoogleEmbed(t *testing.T) {
	g := newGoogleTarget(t, "")
	texts := []string{"The General (1926), a Buster Keaton comedy.", "Paddington 2 (2017), a family film."}
	vecs, err := g.provider.Embedder(recordedGoogleEmbed).Embed(context.Background(), texts)
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vecs) != len(texts) || len(vecs[0]) == 0 || len(vecs[0]) != len(vecs[1]) {
		t.Fatalf("got %d vectors, want %d of one length", len(vecs), len(texts))
	}
	if g.replay == nil && len(vecs[0]) != 768 {
		t.Errorf("vector length = %d, want 768", len(vecs[0]))
	}
	if sent := g.sent(); sent != nil {
		reqs, _ := sent[0]["requests"].([]any)
		if len(reqs) != len(texts) {
			t.Fatalf("requests = %v, want one per text", sent[0]["requests"])
		}
		if d := reqs[0].(map[string]any)["outputDimensionality"]; d != float64(768) {
			t.Errorf("outputDimensionality = %v, want 768", d)
		}
	}
}

func TestContractGoogleBadKey(t *testing.T) {
	const key = "AIza-not-a-real-key"
	g := newGoogleTarget(t, key)
	_, err := g.provider.Model(g.model, ai.Capabilities{}).Chat(context.Background(), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Hello"}},
	})
	if err == nil {
		t.Fatal("Chat with a bad key succeeded")
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("error %q contains the key", err)
	}
	if k := ai.Classify(err); k != ai.FailureAuth {
		t.Errorf("Classify = %q, want auth: Gemini answers a bad key with 400 API_KEY_INVALID", k)
	}
}

func TestNewGoogleNeedsKey(t *testing.T) {
	if _, err := ai.NewGoogle(context.Background(), ai.GoogleConfig{}); err == nil {
		t.Error("NewGoogle without a key succeeded")
	}
}

func TestGoogleNeverReadsEnvKey(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "from-env")
	t.Setenv("GOOGLE_API_KEY", "from-env")
	if _, err := ai.NewGoogle(context.Background(), ai.GoogleConfig{}); err == nil {
		t.Error("NewGoogle took a key from the environment")
	}
}
