package ai_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
)

// The Ollama contract suite runs only against a live Ollama server, the
// harness's private one (`make harness SUITE=model`), with the models the
// suite pulls first. There are no recordings: what it checks is that the
// small local models Mithrandir suggests can do each job through Ollama's
// own API. Without MITHRANDIR_CONTRACT_OLLAMA_URL every test skips.
const (
	envOllamaURL         = "MITHRANDIR_CONTRACT_OLLAMA_URL"
	envOllamaModel       = "MITHRANDIR_CONTRACT_OLLAMA_MODEL"
	envOllamaEmbedModels = "MITHRANDIR_CONTRACT_OLLAMA_EMBED_MODELS"

	defaultOllamaModel       = "qwen3:1.7b"
	defaultOllamaEmbedModels = "embeddinggemma,qwen3-embedding:0.6b"
)

type ollamaTarget struct {
	provider *ai.OllamaProvider
	model    string
	embeds   []string
}

func newOllamaTarget(t *testing.T) ollamaTarget {
	t.Helper()
	url := os.Getenv(envOllamaURL)
	if url == "" {
		t.Skipf("%s is not set; this suite runs on the harness only", envOllamaURL)
	}
	p, err := ai.NewOllama(context.Background(), ai.OllamaConfig{BaseURL: url})
	if err != nil {
		t.Fatalf("NewOllama: %v", err)
	}
	target := ollamaTarget{provider: p, model: defaultOllamaModel, embeds: strings.Split(defaultOllamaEmbedModels, ",")}
	if m := os.Getenv(envOllamaModel); m != "" {
		target.model = m
	}
	if e := os.Getenv(envOllamaEmbedModels); e != "" {
		target.embeds = strings.Split(e, ",")
	}
	return target
}

func TestContractOllamaChat(t *testing.T) {
	o := newOllamaTarget(t)
	resp, err := o.provider.Model(o.model, ai.Capabilities{}).Chat(context.Background(), ai.Request{
		System:   "You are terse.",
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Reply with exactly the word pong and nothing else."}},
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if !strings.Contains(strings.ToLower(resp.Text), "pong") {
		t.Errorf("Text = %q, want it to contain pong", resp.Text)
	}
	if strings.Contains(strings.ToLower(resp.Text), "<think") {
		t.Errorf("Text = %q, want the model's thinking left out", resp.Text)
	}
	if resp.Usage.InputTokens == 0 || resp.Usage.OutputTokens == 0 {
		t.Errorf("Usage = %+v, want both counts", resp.Usage)
	}
}

// Without thinking, a model that thinks by default answers a short question
// in a few tokens rather than hundreds.
func TestContractOllamaNoThinking(t *testing.T) {
	o := newOllamaTarget(t)
	resp, err := o.provider.Model(o.model, ai.Capabilities{}).Chat(context.Background(), ai.Request{
		Messages:   []ai.Message{{Role: ai.RoleUser, Text: "Write a title of at most six words for a conversation about Buster Keaton movies. Answer with the title only."}},
		NoThinking: true,
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if strings.TrimSpace(resp.Text) == "" || resp.Usage.OutputTokens > 60 {
		t.Errorf("Text = %q in %d tokens, want a title in at most 60", resp.Text, resp.Usage.OutputTokens)
	}
}

func TestContractOllamaStream(t *testing.T) {
	o := newOllamaTarget(t)
	var chunks []string
	resp, err := o.provider.Model(o.model, ai.Capabilities{Streaming: true}).Chat(context.Background(), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Count from 1 to 5, separated by spaces, and nothing else."}},
		OnText:   func(c string) error { chunks = append(chunks, c); return nil },
	})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if len(chunks) < 2 {
		t.Errorf("got %d chunks, want the reply streamed", len(chunks))
	}
	if !strings.Contains(resp.Text, "1") || !strings.Contains(resp.Text, "5") {
		t.Errorf("Text = %q, want 1 to 5", resp.Text)
	}
}

func TestContractOllamaTools(t *testing.T) {
	o := newOllamaTarget(t)
	var asked []string
	lookup := ai.NewTool("lookup_movie", "Look up a movie in the library by title.", func(_ context.Context, in movieQuery) (any, error) {
		asked = append(asked, in.Title)
		return map[string]any{"title": "The General", "year": 1926, "director": "Buster Keaton"}, nil
	})
	resp, err := o.provider.Model(o.model, ai.Capabilities{Tools: true}).Chat(context.Background(), ai.Request{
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
}

// Ollama gets no JSON schema, so the shape is asked for in the prompt; a
// small model has to follow it.
func TestContractOllamaStructured(t *testing.T) {
	o := newOllamaTarget(t)
	got, _, err := ai.Structured[film](context.Background(), o.provider.Model(o.model, ai.Capabilities{}), ai.Request{
		Messages: []ai.Message{{Role: ai.RoleUser, Text: "Give the title and release year of the 1999 film The Matrix."}},
	})
	if err != nil {
		t.Fatalf("Structured: %v", err)
	}
	if got.Year != 1999 || !strings.Contains(got.Title, "Matrix") {
		t.Errorf("got %+v, want The Matrix, 1999", got)
	}
}

// Each suggested embedding model returns one vector per text, all of one
// length, and puts a query nearer the film it describes than another film.
func TestContractOllamaEmbed(t *testing.T) {
	o := newOllamaTarget(t)
	texts := []string{
		"a science fiction horror film about a creature loose on a spaceship",
		"Alien (1979): the crew of a space freighter is hunted by a deadly creature.",
		"The General (1926): a Buster Keaton silent comedy about a train chase.",
	}
	for _, name := range o.embeds {
		t.Run(name, func(t *testing.T) {
			vecs, err := o.provider.Embedder(name).Embed(context.Background(), texts)
			if err != nil {
				t.Fatalf("Embed: %v", err)
			}
			if len(vecs) != len(texts) || len(vecs[0]) == 0 || len(vecs[0]) != len(vecs[1]) || len(vecs[1]) != len(vecs[2]) {
				t.Fatalf("got %d vectors, want %d of one length", len(vecs), len(texts))
			}
			if near, far := cosine(vecs[0], vecs[1]), cosine(vecs[0], vecs[2]); near <= far {
				t.Errorf("query is %.3f from Alien and %.3f from The General; want Alien nearer", near, far)
			}
		})
	}
}
