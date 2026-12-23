package ai

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	gai "github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/core"
	"github.com/firebase/genkit/go/core/api"
	"github.com/firebase/genkit/go/core/status"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/compat_oai"
	"github.com/firebase/genkit/go/plugins/middleware"
	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
)

// OpenAICompatibleConfig points at any host that speaks the OpenAI chat
// completions and embeddings API: OpenAI, OpenRouter, llama.cpp, LM Studio,
// vLLM, Ollama's /v1 and others (docs/architecture.md, AI). Chat with
// OpenAI's own API goes through its Responses API instead (see
// usesResponsesAPI).
type OpenAICompatibleConfig struct {
	// Name identifies the provider, lowercase, such as "openrouter".
	Name    string
	BaseURL string
	// APIKey may be empty for local hosts that need none.
	APIKey string
	// HTTPClient, when set, sends every request; tests use it to replay
	// recorded responses.
	HTTPClient *http.Client
}

// Provider is one configured model host. Its models and embedders share a
// Genkit instance of their own.
type Provider struct {
	g *genkit.Genkit
	// defineModel builds a model action with the stated capabilities and
	// registers it with g. defineEmbedder does the same for an embedder, and
	// is nil for a host without embeddings.
	defineModel    func(name string, caps Capabilities) *gai.ModelAction
	defineEmbedder func(name string) *gai.EmbedderAction
	// embedConfig, when set, is the config of every embedding request.
	embedConfig any

	mu        sync.Mutex
	models    map[string]*gai.ModelAction
	embedders map[string]*gai.EmbedderAction
}

// noPrompts is an empty prompt filesystem. Mithrandir builds its prompts in
// code, and without a prompt filesystem Genkit reads ./prompts from the
// working directory, panicking when that directory cannot be read (as the
// image's /home/nonroot cannot by a container run with another --user).
var noPrompts embed.FS

// initGenkit starts Genkit with plugin and no prompt files.
func initGenkit(ctx context.Context, plugin api.Plugin) *genkit.Genkit {
	return genkit.Init(ctx, genkit.WithPlugins(plugin), genkit.WithPromptFS(noPrompts), genkit.WithPromptDir("."))
}

func newProvider(g *genkit.Genkit) *Provider {
	return &Provider{g: g, models: map[string]*gai.ModelAction{}, embedders: map[string]*gai.EmbedderAction{}}
}

// ErrEmbeddingsUnsupported is returned by Embed on a provider whose host has
// no embeddings endpoint, such as Anthropic.
var ErrEmbeddingsUnsupported = errors.New("ai: this provider does not support embeddings")

// NewOpenAICompatible returns a provider for an OpenAI-compatible host.
func NewOpenAICompatible(ctx context.Context, cfg OpenAICompatibleConfig) (*Provider, error) {
	if cfg.Name == "" || cfg.BaseURL == "" {
		return nil, errors.New("ai: provider needs a name and a base URL")
	}
	plugin := &compat_oai.OpenAICompatible{
		Provider: cfg.Name,
		BaseURL:  strings.TrimSuffix(cfg.BaseURL, "/"),
		APIKey:   cfg.APIKey,
	}
	if plugin.APIKey == "" {
		// The OpenAI client refuses to build without a key; local hosts
		// ignore it.
		plugin.APIKey = "none"
	}
	if cfg.HTTPClient != nil {
		plugin.Opts = append(plugin.Opts, option.WithHTTPClient(cfg.HTTPClient))
	}
	p := newProvider(initGenkit(ctx, plugin))
	// Init folded the base URL, key and HTTP client into plugin.Opts, after
	// the options that keep OPENAI_* environment variables out.
	responsesClient := openai.NewClient(plugin.Opts...)
	responsesAPI := usesResponsesAPI(cfg.BaseURL)
	p.defineModel = func(name string, caps Capabilities) *gai.ModelAction {
		var m *gai.ModelAction
		if responsesAPI {
			m = newResponsesModel(&responsesClient, plugin.Provider, name, caps)
		} else {
			m = plugin.NewModel(name, gai.ModelOptions{
				Label:    plugin.Provider + " " + name,
				Supports: modelSupports(caps),
			})
		}
		genkit.RegisterAction(p.g, m)
		return m
	}
	p.defineEmbedder = func(name string) *gai.EmbedderAction {
		e := plugin.NewEmbedder(name, &gai.EmbedderOptions{Label: plugin.Provider + " " + name})
		genkit.RegisterAction(p.g, e)
		return e
	}
	return p, nil
}

// modelSupports tells Genkit what a model can do from the capabilities the
// caller stated. A model with JSONSchema is constrained natively on requests
// without tools; one without gets the schema as prompt instructions.
func modelSupports(caps Capabilities) *gai.ModelSupports {
	constrained := gai.ConstrainedSupportNone
	if caps.JSONSchema {
		constrained = gai.ConstrainedSupportNoTools
	}
	return &gai.ModelSupports{
		Multiturn:   true,
		SystemRole:  true,
		Tools:       caps.Tools,
		ToolChoice:  caps.Tools,
		Output:      []string{"text", "json"},
		Constrained: constrained,
	}
}

// Model returns the named chat model with the stated capabilities.
func (p *Provider) Model(name string, caps Capabilities) Model {
	p.mu.Lock()
	defer p.mu.Unlock()
	m, ok := p.models[name]
	if !ok {
		m = p.defineModel(name, caps)
		p.models[name] = m
	}
	return &genkitModel{g: p.g, model: m, caps: caps}
}

// Embedder returns the named embedding model. On a provider without
// embeddings, its Embed returns ErrEmbeddingsUnsupported.
func (p *Provider) Embedder(name string) Embedder {
	if p.defineEmbedder == nil {
		return unsupportedEmbedder{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.embedders[name]
	if !ok {
		e = p.defineEmbedder(name)
		p.embedders[name] = e
	}
	return &genkitEmbedder{g: p.g, embedder: e, config: p.embedConfig}
}

type genkitModel struct {
	g     *genkit.Genkit
	model gai.Model
	caps  Capabilities
	// config, when set, is the provider config of every request, but for one
	// with NoThinking where noThinking is set.
	config, noThinking any
}

func (m *genkitModel) Capabilities() Capabilities { return m.caps }

func (m *genkitModel) Chat(ctx context.Context, req Request) (*Response, error) {
	if len(req.Tools) > 0 && req.Output != nil {
		return nil, ErrToolsWithSchema
	}
	if len(req.Tools) > 0 && !m.caps.Tools {
		return nil, errors.New("ai: model does not support tools")
	}
	msgs, err := toGenkit(req.Messages)
	if err != nil {
		return nil, err
	}
	opts := []gai.GenerateOption{gai.WithModel(m.model), gai.WithMessages(msgs...)}
	config := m.config
	if req.NoThinking && m.noThinking != nil {
		config = m.noThinking
	}
	if config != nil {
		opts = append(opts, gai.WithConfig(config))
	}
	if req.System != "" {
		opts = append(opts, gai.WithSystem("%s", req.System))
	}
	if len(req.Tools) > 0 {
		refs := make([]gai.ToolRef, len(req.Tools))
		for i, t := range req.Tools {
			refs[i] = genkitTool(t)
		}
		turns := req.MaxToolTurns
		if turns <= 0 {
			turns = DefaultMaxToolTurns
		}
		// SoftToolErrors also answers calls whose input fails the schema
		// and calls to tools that do not exist.
		opts = append(opts, gai.WithTools(refs...), gai.WithMaxTurns(turns), gai.WithUse(&middleware.SoftToolErrors{}))
		if req.ReturnToolCalls {
			opts = append(opts, gai.WithReturnToolRequests(true))
		}
	}
	if req.Output != nil {
		opts = append(opts, gai.WithOutputType(req.Output))
	}
	streamed := req.OnText != nil && m.caps.Streaming
	if streamed {
		opts = append(opts, gai.WithStreaming(func(_ context.Context, c *gai.ModelResponseChunk) error {
			if t := c.Text(); t != "" {
				return req.OnText(t)
			}
			return nil
		}))
	}
	resp, err := genkit.Generate(ctx, m.g, opts...)
	usage := totalUsage(resp)
	// A call that fails after reaching the model still spent tokens, so its
	// error carries them for the meter.
	fail := func(err error) (*Response, error) {
		if usage == (Usage{}) {
			return nil, err
		}
		return nil, &usageError{err: err, usage: usage}
	}
	if errors.Is(err, status.ErrInvalidOutput) {
		return fail(fmt.Errorf("%w: %w", ErrInvalidOutput, err))
	}
	if err != nil {
		return fail(fmt.Errorf("ai: generate: %w", err))
	}
	out := &Response{Text: resp.Text(), Usage: usage}
	var hist []*gai.Message
	for _, h := range resp.History() {
		if h.Role != gai.RoleSystem {
			hist = append(hist, h)
		}
	}
	if len(hist) > len(msgs) {
		if out.Messages, err = fromGenkit(hist[len(msgs):]); err != nil {
			return fail(err)
		}
	}
	if req.Output != nil {
		if err := resp.Output(req.Output); err != nil {
			return fail(fmt.Errorf("%w: %w", ErrInvalidOutput, err))
		}
	}
	if req.OnText != nil && !streamed && out.Text != "" {
		if err := req.OnText(out.Text); err != nil {
			return fail(err)
		}
	}
	return out, nil
}

// totalUsage is the token count of every model round of a generate run:
// each round of the tool loop, and any retry. resp.Usage holds only the
// last round. resp may be nil or a partial response after a failure.
func totalUsage(resp *gai.ModelResponse) Usage {
	if resp == nil {
		return Usage{}
	}
	u := resp.TotalUsage
	if u == nil {
		u = resp.Usage
	}
	if u == nil {
		return Usage{}
	}
	// Gemini and OpenAI report thinking apart from the reply, and bill it
	// as output.
	return Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens + u.ThoughtsTokens,
		CacheReadTokens: u.CachedContentTokens, CacheWriteTokens: u.CacheWriteTokens}
}

// usageError is the error of a call that failed after spending tokens.
type usageError struct {
	err   error
	usage Usage
}

func (e *usageError) Error() string { return e.err.Error() }
func (e *usageError) Unwrap() error { return e.err }

// spentUsage returns the tokens a failed call reports having spent.
func spentUsage(err error) Usage {
	var ue *usageError
	if errors.As(err, &ue) {
		return ue.usage
	}
	return Usage{}
}

// genkitTool wraps t so that Genkit sees its generated input schema and
// every failure comes back to the model as a result.
func genkitTool(t Tool) gai.Tool {
	return gai.NewTool(t.Name, t.Description, func(tc *gai.ToolContext, input any) (any, error) {
		raw, err := json.Marshal(input)
		if err != nil {
			return toolError(fmt.Errorf("invalid input for %s: %w", t.Name, err)), nil
		}
		return t.call(tc, raw), nil
	}, gai.WithInputSchema(core.InferSchemaMap(t.input)))
}

type unsupportedEmbedder struct{}

func (unsupportedEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	return nil, ErrEmbeddingsUnsupported
}

type genkitEmbedder struct {
	g        *genkit.Genkit
	embedder gai.Embedder
	config   any
}

func (e *genkitEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	opts := []gai.EmbedderOption{gai.WithEmbedder(e.embedder), gai.WithTextDocs(texts...)}
	if e.config != nil {
		opts = append(opts, gai.WithConfig(e.config))
	}
	resp, err := genkit.Embed(ctx, e.g, opts...)
	if err != nil {
		return nil, fmt.Errorf("ai: embed: %w", err)
	}
	if len(resp.Embeddings) != len(texts) {
		return nil, fmt.Errorf("ai: embed: got %d vectors for %d texts", len(resp.Embeddings), len(texts))
	}
	out := make([][]float32, len(resp.Embeddings))
	for i, v := range resp.Embeddings {
		out[i] = v.Embedding
	}
	return out, nil
}

func toGenkit(msgs []Message) ([]*gai.Message, error) {
	out := make([]*gai.Message, 0, len(msgs))
	for _, m := range msgs {
		var parts []*gai.Part
		if m.Text != "" {
			parts = append(parts, gai.NewTextPart(m.Text))
		}
		for _, c := range m.ToolCalls {
			var in any
			if err := json.Unmarshal(c.Input, &in); err != nil {
				return nil, fmt.Errorf("ai: tool call %s input: %w", c.Name, err)
			}
			part := gai.NewToolRequestPart(&gai.ToolRequest{Ref: c.ID, Name: c.Name, Input: in})
			if len(c.Signature) > 0 {
				part.Metadata = map[string]any{"signature": c.Signature}
			}
			parts = append(parts, part)
		}
		for _, r := range m.ToolResults {
			var res any
			if err := json.Unmarshal(r.Output, &res); err != nil {
				return nil, fmt.Errorf("ai: tool result %s output: %w", r.Name, err)
			}
			parts = append(parts, gai.NewToolResponsePart(&gai.ToolResponse{Ref: r.ID, Name: r.Name, Output: res}))
		}
		role := gai.RoleUser
		switch m.Role {
		case RoleAssistant:
			role = gai.RoleModel
		case RoleTool:
			role = gai.RoleTool
		case RoleUser:
		default:
			return nil, fmt.Errorf("ai: unknown message role %q", m.Role)
		}
		out = append(out, &gai.Message{Role: role, Content: parts})
	}
	return out, nil
}

func fromGenkit(msgs []*gai.Message) ([]Message, error) {
	out := make([]Message, 0, len(msgs))
	for _, gm := range msgs {
		m := Message{Role: RoleUser}
		switch gm.Role {
		case gai.RoleModel:
			m.Role = RoleAssistant
		case gai.RoleTool:
			m.Role = RoleTool
		}
		for _, p := range gm.Content {
			switch {
			case p.IsToolRequest():
				in, err := json.Marshal(p.ToolRequest.Input)
				if err != nil {
					return nil, err
				}
				m.ToolCalls = append(m.ToolCalls, ToolCall{ID: p.ToolRequest.Ref, Name: p.ToolRequest.Name, Input: in, Signature: partSignature(p)})
			case p.IsToolResponse():
				res, err := json.Marshal(p.ToolResponse.Output)
				if err != nil {
					return nil, err
				}
				m.ToolResults = append(m.ToolResults, ToolResult{ID: p.ToolResponse.Ref, Name: p.ToolResponse.Name, Output: res})
			case p.IsText():
				m.Text += p.Text
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// partSignature returns the opaque signature a host attached to a part, such
// as Gemini's thought signature on a function call, which the host needs
// back with the call on the next request. A JSON round trip leaves it
// base64 text.
func partSignature(p *gai.Part) []byte {
	switch sig := p.Metadata["signature"].(type) {
	case []byte:
		return sig
	case string:
		if b, err := base64.StdEncoding.DecodeString(sig); err == nil {
			return b
		}
	}
	return nil
}
