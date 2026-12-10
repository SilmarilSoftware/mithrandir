package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Host is a connected model provider: its chat models and embedders.
type Host interface {
	Model(name string, caps Capabilities) Model
	Embedder(name string) Embedder
}

// ErrTypeUnsupported is returned for a provider type Mithrandir cannot
// call.
var ErrTypeUnsupported = errors.New("ai: this provider type is not supported yet")

// ErrListUnsupported is returned by ListModels for a host that cannot list
// its models.
var ErrListUnsupported = errors.New("ai: this provider cannot list its models")

// Connect opens p's API key and returns a client for its host. A setup
// mistake, such as an Anthropic provider without a key, wraps
// ErrInvalidSettings; a host other than the fixed one is ErrSettingsFixed.
func (s *Settings) Connect(ctx context.Context, p store.AIProvider) (Host, error) {
	if err := s.reachable(p); err != nil {
		return nil, err
	}
	key, err := s.openKey(p)
	if err != nil {
		return nil, err
	}
	switch p.Type {
	case TypeOpenAICompatible:
		return NewOpenAICompatible(ctx, OpenAICompatibleConfig{
			Name: "provider-" + p.ID, BaseURL: p.BaseURL, APIKey: key, HTTPClient: s.client(),
		})
	case TypeOllama:
		return NewOllama(ctx, OllamaConfig{BaseURL: p.BaseURL, APIKey: key, HTTPClient: s.client()})
	case TypeAnthropic:
		if key == "" {
			return nil, fmt.Errorf("%w: an Anthropic provider needs an API key", ErrInvalidSettings)
		}
		return NewAnthropic(ctx, AnthropicConfig{APIKey: key, BaseURL: p.BaseURL, HTTPClient: s.client()})
	case TypeGoogle:
		if key == "" {
			return nil, fmt.Errorf("%w: a Google provider needs an API key", ErrInvalidSettings)
		}
		return NewGoogle(ctx, GoogleConfig{APIKey: key, BaseURL: p.BaseURL, HTTPClient: s.client()})
	case TypeBuiltin:
		return s.builtin.host(ctx, s.BuiltinModelDir)
	}
	return nil, fmt.Errorf("%w: %s", ErrTypeUnsupported, p.Type)
}

func (s *Settings) openKey(p store.AIProvider) (string, error) {
	if len(p.APIKeySealed) == 0 {
		return "", nil
	}
	key, err := s.Sealer.Open(p.APIKeySealed, APIKeyAD(p.ID))
	if err != nil {
		return "", fmt.Errorf("open api key: %w", err)
	}
	return string(key), nil
}

// listTimeout bounds one model list request.
const listTimeout = 30 * time.Second

// ModelInfo is one model a host serves. Caps and Price are set only when
// the host reports them, as OpenRouter does.
type ModelInfo struct {
	Name  string
	Caps  *Capabilities
	Price *Price
}

// ListModels returns the models p's host serves, sorted by name. A host that
// cannot list is ErrListUnsupported; a failed request wraps ErrHost.
func (s *Settings) ListModels(ctx context.Context, p store.AIProvider) ([]ModelInfo, error) {
	if err := s.reachable(p); err != nil {
		return nil, err
	}
	if p.Type == TypeBuiltin {
		return []ModelInfo{{Name: BuiltinEmbedModel}}, nil
	}
	key, err := s.openKey(p)
	if err != nil {
		return nil, err
	}
	base := strings.TrimSuffix(defaultBaseURL(p), "/")
	var (
		url    string
		header = http.Header{}
		decode func([]byte) ([]ModelInfo, error)
	)
	bearer := func() {
		if key != "" {
			header.Set("Authorization", "Bearer "+key)
		}
	}
	switch p.Type {
	case TypeOpenAICompatible:
		url, decode = base+"/models", decodeIDList
		bearer()
	case TypeOllama:
		url, decode = base+"/api/tags", decodeOllamaTags
		bearer()
	case TypeAnthropic:
		url, decode = base+"/v1/models?limit=1000", decodeIDList
		header.Set("X-Api-Key", key)
		header.Set("Anthropic-Version", "2023-06-01")
	case TypeGoogle:
		url, decode = base+"/v1beta/models?pageSize=1000", decodeGoogleModels
		header.Set("X-Goog-Api-Key", key)
	default:
		return nil, ErrListUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHost, err)
	}
	req.Header = header
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHost, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHost, err)
	}
	if resp.StatusCode != http.StatusOK {
		code := resp.StatusCode
		if p.Type == TypeGoogle && code == http.StatusBadRequest && bytes.Contains(body, []byte("API_KEY_INVALID")) {
			code = http.StatusUnauthorized // Gemini's answer to an unknown key
		}
		return nil, fmt.Errorf("%w: %w", ErrHost, &StatusError{Code: code})
	}
	models, err := decode(body)
	if err != nil {
		return nil, fmt.Errorf("%w: unreadable model list: %w", ErrHost, err)
	}
	slices.SortStableFunc(models, func(a, b ModelInfo) int { return strings.Compare(a.Name, b.Name) })
	return slices.CompactFunc(models, func(a, b ModelInfo) bool { return a.Name == b.Name }), nil
}

// ErrHost wraps a failed request to a provider's host.
var ErrHost = errors.New("ai: the provider's host failed")

// decodeIDList reads the {"data": [{"id": ...}]} list OpenAI and Anthropic
// both serve. OpenRouter adds supported_parameters, context_length and
// pricing to each entry; where they are present they become the model's
// capabilities and price.
func decodeIDList(body []byte) ([]ModelInfo, error) {
	var v struct {
		Data []struct {
			ID                  string    `json:"id"`
			ContextLength       int       `json:"context_length"`
			SupportedParameters *[]string `json:"supported_parameters"`
			Pricing             *struct {
				Prompt     string `json:"prompt"`
				Completion string `json:"completion"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, err
	}
	models := make([]ModelInfo, 0, len(v.Data))
	for _, m := range v.Data {
		if m.ID == "" {
			continue
		}
		info := ModelInfo{Name: m.ID}
		if params := m.SupportedParameters; params != nil {
			info.Caps = &Capabilities{
				Tools:         slices.Contains(*params, "tools"),
				JSONSchema:    slices.Contains(*params, "structured_outputs"),
				ContextTokens: max(m.ContextLength, 0),
			}
		}
		if pr := m.Pricing; pr != nil {
			in, okIn := perMillion(pr.Prompt)
			out, okOut := perMillion(pr.Completion)
			if okIn && okOut {
				info.Price = &Price{Input: in, Output: out}
			}
		}
		models = append(models, info)
	}
	return models, nil
}

// notChatGemini names Gemini API models that generate content but cannot
// chat: speech, images, music, live audio and agents.
var notChatGemini = regexp.MustCompile(`tts|image|banana|transcribe|audio|live|omni|computer-use|robotics`)

// decodeGoogleModels reads the Gemini API's model list, keeping the Gemini
// and Gemma chat models and the embedding models. Names come as
// "models/gemini-…".
func decodeGoogleModels(body []byte) ([]ModelInfo, error) {
	var v struct {
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, err
	}
	models := make([]ModelInfo, 0, len(v.Models))
	for _, m := range v.Models {
		name := strings.TrimPrefix(m.Name, "models/")
		chat := slices.Contains(m.Methods, "generateContent") &&
			(strings.HasPrefix(name, "gemini-") || strings.HasPrefix(name, "gemma-")) && !notChatGemini.MatchString(name)
		if !chat && !slices.Contains(m.Methods, "embedContent") {
			continue
		}
		models = append(models, ModelInfo{Name: name})
	}
	return models, nil
}

func decodeOllamaTags(body []byte) ([]ModelInfo, error) {
	var v struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, err
	}
	models := make([]ModelInfo, 0, len(v.Models))
	for _, m := range v.Models {
		if m.Name != "" {
			models = append(models, ModelInfo{Name: m.Name})
		}
	}
	return models, nil
}

// CheckResult is the outcome of one capability check. When OK is false,
// either Err is the call that failed (see Explain) or Error says how the
// model's answer fell short.
type CheckResult struct {
	OK    bool
	Error string
	Err   error
}

// TestResult says which capabilities passed when a model was tested.
type TestResult struct {
	Tools      CheckResult
	Structured CheckResult
}

// checkTimeout bounds each capability check; a local model on a CPU can be
// slow.
const checkTimeout = 2 * time.Minute

type addInput struct {
	A int `json:"a"`
	B int `json:"b"`
}

type sumOutput struct {
	Sum *int `json:"sum"`
}

// TestModel runs a tiny tool call and a tiny structured output call against
// m, so an admin can see what a model supports before a job relies on it
// ("OpenAI-compatible" support varies by host and model).
func TestModel(ctx context.Context, m Model) TestResult {
	return TestResult{Tools: checkTools(ctx, m), Structured: checkStructured(ctx, m)}
}

func checkTools(ctx context.Context, m Model) CheckResult {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	add := NewTool("add", "Adds two whole numbers.", func(_ context.Context, in addInput) (any, error) {
		return map[string]int{"sum": in.A + in.B}, nil
	})
	resp, err := m.Chat(ctx, Request{
		Messages:     []Message{{Role: RoleUser, Text: "Use the add tool to add 2 and 3, then say the result."}},
		Tools:        []Tool{add},
		MaxToolTurns: 2,
	})
	if err != nil {
		return failed(err)
	}
	for _, msg := range resp.Messages {
		for _, c := range msg.ToolCalls {
			if c.Name == add.Name {
				return CheckResult{OK: true}
			}
		}
	}
	return CheckResult{Error: "The model answered without calling the tool."}
}

func checkStructured(ctx context.Context, m Model) CheckResult {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	out, _, err := Structured[sumOutput](ctx, m, Request{
		Messages: []Message{{Role: RoleUser, Text: `What is 2 plus 3? Reply with JSON like {"sum": 0}.`}},
	})
	if err != nil {
		return failed(err)
	}
	if out.Sum == nil {
		return CheckResult{Error: `The reply had no "sum" field.`}
	}
	return CheckResult{OK: true}
}

func failed(err error) CheckResult { return CheckResult{Err: err} }
