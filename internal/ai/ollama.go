package ai

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	gai "github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/ollama"
)

// OllamaConfig points at an Ollama server through its native API (/api/chat
// and /api/embed). Mithrandir never pulls models; the admin pulls them.
type OllamaConfig struct {
	// BaseURL is the server root, such as http://ollama:11434.
	BaseURL string
	// APIKey is sent as a bearer token, for a server behind an
	// authenticating proxy. Empty for a plain local server.
	APIKey string
	// Timeout bounds one model request. Zero means DefaultOllamaTimeout.
	Timeout time.Duration
	// HTTPClient, when set, sends every request.
	HTTPClient *http.Client
}

// DefaultOllamaTimeout bounds one request to a local model, which can be
// slow on modest hardware. Genkit's own default of 30 seconds is too short
// for categorization on a CPU.
const DefaultOllamaTimeout = 5 * time.Minute

// ollamaEmbedDimensions is passed to Genkit, which needs a positive number
// but only uses it as metadata. Mithrandir records the real length of the
// vectors it gets back.
const ollamaEmbedDimensions = 1

// OllamaProvider is one configured Ollama server, with a Genkit instance of
// its own.
type OllamaProvider struct {
	g      *genkit.Genkit
	plugin *ollama.Ollama

	mu        sync.Mutex
	models    map[string]gai.Model
	embedders map[string]gai.Embedder
}

// NewOllama returns a provider for an Ollama server.
func NewOllama(ctx context.Context, cfg OllamaConfig) (*OllamaProvider, error) {
	if cfg.BaseURL == "" {
		return nil, errors.New("ai: Ollama provider needs a base URL")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultOllamaTimeout
	}
	// The plugin falls back to the OLLAMA_API_KEY environment variable when
	// no Authorization header is set. Always set one, so the configured key,
	// or none, is what the server sees.
	auth := "Bearer"
	if cfg.APIKey != "" {
		auth = "Bearer " + cfg.APIKey
	}
	plugin := &ollama.Ollama{
		ServerAddress: strings.TrimSuffix(cfg.BaseURL, "/"),
		Timeout:       int(timeout.Round(time.Second) / time.Second),
		Headers:       http.Header{"Authorization": {auth}},
		HTTPClient:    cfg.HTTPClient,
	}
	g := initGenkit(ctx, plugin)
	return &OllamaProvider{
		g:         g,
		plugin:    plugin,
		models:    map[string]gai.Model{},
		embedders: map[string]gai.Embedder{},
	}, nil
}

// Model returns the named chat model. The plugin cannot send a JSON schema
// to Ollama, so structured output is always asked for in the prompt: the
// returned model reports JSONSchema false whatever caps says. Tools and a
// schema are never combined in one request (ErrToolsWithSchema).
//
// Every request sets num_ctx to caps.ContextTokens, the window Mithrandir
// sizes its prompts for. Ollama otherwise runs the model at its own default
// (4k under 24 GiB of VRAM) and silently cuts a longer prompt from the
// front, instructions first. An unknown window (zero) leaves Ollama's
// default, which is at least the 4k Mithrandir then assumes.
func (p *OllamaProvider) Model(name string, caps Capabilities) Model {
	caps.JSONSchema = false
	p.mu.Lock()
	defer p.mu.Unlock()
	m, ok := p.models[name]
	if !ok {
		m = p.plugin.DefineModel(p.g, ollama.ModelDefinition{Name: name, Type: "chat"}, &gai.ModelOptions{
			Label: "ollama " + name,
			Supports: &gai.ModelSupports{
				Multiturn:   true,
				SystemRole:  true,
				Tools:       caps.Tools,
				Constrained: gai.ConstrainedSupportNone,
			},
		})
		p.models[name] = m
	}
	// Ollama accepts think false for every model, those that never think
	// included.
	noThinking := &ollama.GenerateContentConfig{Think: ollama.ThinkEnabled(false)}
	var config any
	if n := caps.ContextTokens; n > 0 {
		config = &ollama.GenerateContentConfig{NumCtx: &n}
		noThinking.NumCtx = &n
	}
	return &genkitModel{g: p.g, model: m, caps: caps, config: config, noThinking: noThinking}
}

// Embedder returns the named embedding model.
func (p *OllamaProvider) Embedder(name string) Embedder {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.embedders[name]
	if !ok {
		e = p.plugin.DefineEmbedder(p.g, name, ollamaEmbedDimensions, &gai.EmbedderOptions{Label: "ollama " + name})
		p.embedders[name] = e
	}
	return &genkitEmbedder{g: p.g, embedder: e}
}
