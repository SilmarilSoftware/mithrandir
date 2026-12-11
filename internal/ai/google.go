package ai

import (
	"context"
	"errors"
	"net/http"
	"strings"

	gai "github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/googlegenai"
	"google.golang.org/genai"
)

// GoogleBaseURL is the Gemini API endpoint used when a config names none.
const GoogleBaseURL = "https://generativelanguage.googleapis.com"

// googleEmbedDimensions is the vector length asked of Gemini embedding
// models. gemini-embedding-001 returns 3,072 numbers by default; 768 is one
// of the sizes Google recommends and keeps the search index a quarter the
// size. Search ranks by cosine similarity, so the shorter vectors need no
// normalizing.
const googleEmbedDimensions = 768

// GoogleConfig configures the native Google provider (Gemini models on the
// Gemini API).
type GoogleConfig struct {
	APIKey string
	// BaseURL overrides GoogleBaseURL, for a proxy or a test server.
	BaseURL string
	// HTTPClient, when set, sends every request; tests use it to replay
	// recorded responses.
	HTTPClient *http.Client
}

// NewGoogle returns a provider for Gemini models through Genkit's Google
// GenAI plugin. Chat supports tools and structured output, and Gemini
// embedding models serve Embed.
//
// The provider never reads GEMINI_API_KEY or GOOGLE_API_KEY: the key and
// endpoint come only from cfg, which comes from the sealed settings.
func NewGoogle(ctx context.Context, cfg GoogleConfig) (*Provider, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("ai: the Google provider needs an API key")
	}
	baseURL := strings.TrimSuffix(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = GoogleBaseURL
	}
	plugin := &googlegenai.GoogleAI{
		APIKey:  cfg.APIKey,
		BaseURL: baseURL,
		// Pinned: google.golang.org/genai v1.81 moved its default from
		// v1beta to v1, and Genkit's plugin is written against v1beta
		// (thought signatures, structured output, embeddings). Moving to
		// v1 is a deliberate change with re-recorded contracts, not a
		// side effect of a dependency bump.
		APIVersion: "v1beta",
		HTTPClient: cfg.HTTPClient,
		// Filled in by defineModel before each model resolves, so the
		// capabilities the caller states win over the plugin's catalog.
		Models: map[string]gai.ModelOptions{},
	}
	p := newProvider(initGenkit(ctx, plugin))
	// Provider.Model holds p.mu around defineModel, which serialises writes
	// to plugin.Models with the resolution that reads it.
	p.defineModel = func(name string, caps Capabilities) *gai.ModelAction {
		plugin.Models[name] = gai.ModelOptions{
			Label:    "Google " + name,
			Supports: modelSupports(caps),
		}
		m, _ := genkit.LookupModel(p.g, "googleai/"+name).(*gai.ModelAction)
		return m
	}
	p.defineEmbedder = func(name string) *gai.EmbedderAction {
		e, _ := genkit.LookupEmbedder(p.g, "googleai/"+name).(*gai.EmbedderAction)
		return e
	}
	dims := int32(googleEmbedDimensions)
	p.embedConfig = &genai.EmbedContentConfig{OutputDimensionality: &dims}
	return p, nil
}
