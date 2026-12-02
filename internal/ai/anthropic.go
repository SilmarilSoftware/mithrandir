package ai

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/option"
	gai "github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/anthropic"
)

// AnthropicBaseURL is the Anthropic API endpoint used when a config names
// none.
const AnthropicBaseURL = "https://api.anthropic.com"

// AnthropicConfig configures the native Anthropic provider (Claude models).
type AnthropicConfig struct {
	APIKey string
	// BaseURL overrides AnthropicBaseURL, for a proxy or a test server.
	BaseURL string
	// HTTPClient, when set, sends every request; tests use it to replay
	// recorded responses.
	HTTPClient *http.Client
}

// NewAnthropic returns a provider for Claude models through Genkit's
// Anthropic plugin. Chat supports tools and structured output; Anthropic has
// no embeddings endpoint, so its embedders return ErrEmbeddingsUnsupported.
//
// The provider never reads ANTHROPIC_* environment variables: the key and
// endpoint come only from cfg, which comes from the sealed settings.
func NewAnthropic(ctx context.Context, cfg AnthropicConfig) (*Provider, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("ai: the Anthropic provider needs an API key")
	}
	baseURL := strings.TrimSuffix(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = AnthropicBaseURL
	}
	opts := []option.RequestOption{anthropicCaching()}
	if cfg.HTTPClient != nil {
		opts = append(opts, option.WithHTTPClient(cfg.HTTPClient))
	}
	plugin := &anthropic.Anthropic{
		APIKey:  cfg.APIKey,
		BaseURL: baseURL,
		Opts:    opts,
		// Filled in by defineModel before each model resolves, so the
		// capabilities the caller states win over the plugin's catalog.
		Models: map[string]gai.ModelOptions{},
	}
	p := newProvider(genkit.Init(ctx, genkit.WithPlugins(plugin)))
	// Provider.Model holds p.mu around defineModel, which serialises writes
	// to plugin.Models with the resolution that reads it.
	p.defineModel = func(name string, caps Capabilities) *gai.ModelAction {
		plugin.Models[name] = gai.ModelOptions{
			Label:    "Anthropic " + name,
			Supports: modelSupports(caps),
		}
		m, _ := genkit.LookupModel(p.g, "anthropic/"+name).(*gai.ModelAction)
		return m
	}
	return p, nil
}
