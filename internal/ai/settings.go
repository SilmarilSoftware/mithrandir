package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Provider types an admin can configure (see the spec's plugin table).
const (
	TypeOpenAICompatible = "openai_compatible"
	TypeOllama           = "ollama"
	TypeAnthropic        = "anthropic"
	TypeGoogle           = "google"
	// TypeBuiltin runs BuiltinEmbedModel inside Mithrandir: no host, no key.
	TypeBuiltin = "builtin"
)

// Model roles: each has its own provider and model.
const (
	ModelRoleChat       = "chat"
	ModelRoleCategorize = "categorize"
	ModelRoleEmbed      = "embed"
)

// CanEmbed reports whether a provider type serves embedding models.
// Anthropic has none.
func CanEmbed(providerType string) bool { return providerType != TypeAnthropic }

// ErrInvalidSettings wraps every validation failure of provider settings.
var ErrInvalidSettings = errors.New("ai: invalid provider settings")

// ErrSettingsFixed refuses a change to fixed model settings, and a call to
// any host but the fixed one (see Settings.FixedBaseURL).
var ErrSettingsFixed = errors.New("the demo's model settings are fixed")

// APIKeyAD binds a sealed API key to its provider row.
func APIKeyAD(providerID string) seal.AD {
	return seal.AD{Table: "ai_providers", Column: "api_key_sealed", ID: providerID}
}

// ProviderSettings are what an admin enters for a provider.
type ProviderSettings struct {
	Type    string
	Name    string
	BaseURL string
	// APIKey nil keeps the stored key (none on create); "" removes it.
	APIKey *string
	Caps   Capabilities
	// MonthlyTokenCap refuses calls once reached in a calendar month (UTC).
	// Zero means no cap; nil keeps the stored cap (none on create).
	MonthlyTokenCap *int64
}

// Settings stores model provider settings, sealing API keys on the way in.
// Keys are opened only by Connect and ListModels, which call the host.
type Settings struct {
	Sealer *seal.Sealer
	NewID  func() string
	// HTTPClient, when set, sends every request to a model host. Nil means
	// the guarded client, which refuses link-local and cloud metadata
	// addresses and redirects to another host. Only tests set it.
	HTTPClient *http.Client
	// Usage records every metered call and holds the token caps.
	Usage UsageStore
	// Observe, if set, is told about every metered call: its role, the
	// provider's type, its tokens (with the part of the input read from and
	// written to the prompt cache) and whether it succeeded.
	Observe func(role, providerKind string, inputTokens, outputTokens, cacheRead, cacheWrite int, ok bool)
	// Tracer, if set, records a span for every metered call, carrying the
	// role, provider type, model name and token counts only: never a
	// prompt, reply or key.
	Tracer trace.Tracer
	// Clock times calls and picks the month for the cap. Nil means time.Now.
	Clock func() time.Time
	// Logger reports usage that could not be recorded. Nil discards it.
	Logger *slog.Logger
	// BuiltinModelDir holds the builtin embedding model's files; empty means
	// they are not installed and the builtin provider cannot embed.
	BuiltinModelDir string
	// FixedBaseURL, when set (demo mode), fixes the model settings: providers
	// cannot be added or changed, and Connect and ListModels refuse every
	// provider whose base URL is not this one, so no model call goes anywhere
	// but the bundled fake. The builtin provider calls no host and is allowed.
	FixedBaseURL string

	prices  priceCache
	builtin builtinRuntime

	guardOnce sync.Once
	guarded   *http.Client
}

// client returns HTTPClient, or the guarded client when it is nil.
func (s *Settings) client() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	s.guardOnce.Do(func() { s.guarded = newGuardedClient(nil, nil) })
	return s.guarded
}

// Fixed reports whether the model settings are fixed (see FixedBaseURL).
func (s *Settings) Fixed() bool { return s != nil && s.FixedBaseURL != "" }

// reachable refuses a provider whose host is not the fixed one.
func (s *Settings) reachable(p store.AIProvider) error {
	if s.Fixed() && p.Type != TypeBuiltin && p.BaseURL != s.FixedBaseURL {
		return ErrSettingsFixed
	}
	return nil
}

// CreateProvider validates and adds a provider.
func (s *Settings) CreateProvider(ctx context.Context, a *store.Admin, in ProviderSettings) (store.AIProvider, error) {
	if s.Fixed() {
		return store.AIProvider{}, ErrSettingsFixed
	}
	p, err := in.provider(s.NewID())
	if err != nil {
		return store.AIProvider{}, err
	}
	if err := s.sealKey(&p, in.APIKey); err != nil {
		return store.AIProvider{}, err
	}
	return a.CreateAIProvider(ctx, p)
}

// UpdateProvider validates and replaces a provider's settings, keeping its
// key unless in.APIKey is set or the base URL now names another scheme, host
// or port: a key only ever goes to the host it was entered for. An unknown
// provider is store.ErrNotFound.
func (s *Settings) UpdateProvider(ctx context.Context, a *store.Admin, id string, in ProviderSettings) (store.AIProvider, error) {
	if s.Fixed() {
		return store.AIProvider{}, ErrSettingsFixed
	}
	p, err := in.provider(id)
	if err != nil {
		return store.AIProvider{}, err
	}
	old, err := a.AIProvider(ctx, id)
	if err != nil {
		return store.AIProvider{}, err
	}
	if sameHost(old, p) {
		p.APIKeySealed = old.APIKeySealed
	}
	if in.MonthlyTokenCap == nil {
		p.MonthlyTokenCap = old.MonthlyTokenCap
	}
	if err := s.sealKey(&p, in.APIKey); err != nil {
		return store.AIProvider{}, err
	}
	return a.UpdateAIProvider(ctx, p)
}

// defaultBaseURL is p's base URL, or its cloud host's default endpoint when
// it names none.
func defaultBaseURL(p store.AIProvider) string {
	if p.BaseURL != "" {
		return p.BaseURL
	}
	switch p.Type {
	case TypeAnthropic:
		return AnthropicBaseURL
	case TypeGoogle:
		return GoogleBaseURL
	}
	return ""
}

// sameHost reports whether two provider rows send requests to the same
// scheme, host and port. A cloud provider's empty base URL means its
// default endpoint.
func sameHost(a, b store.AIProvider) bool {
	return origin(a) == origin(b)
}

func origin(p store.AIProvider) string {
	base := defaultBaseURL(p)
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return base
	}
	scheme, port := strings.ToLower(u.Scheme), u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}
	return scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

func (s *Settings) sealKey(p *store.AIProvider, key *string) error {
	switch {
	case key == nil:
		return nil
	case *key == "":
		p.APIKeySealed = nil
		return nil
	}
	sealed, err := s.Sealer.Seal([]byte(*key), APIKeyAD(p.ID))
	if err != nil {
		return fmt.Errorf("seal api key: %w", err)
	}
	p.APIKeySealed = sealed
	return nil
}

// provider checks the settings and returns them as a row without a key.
func (in ProviderSettings) provider(id string) (store.AIProvider, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return store.AIProvider{}, fmt.Errorf("%w: a name is required", ErrInvalidSettings)
	}
	switch in.Type {
	case TypeOpenAICompatible, TypeOllama:
		if in.BaseURL == "" {
			return store.AIProvider{}, fmt.Errorf("%w: a %s provider needs a base URL", ErrInvalidSettings, in.Type)
		}
	case TypeAnthropic, TypeGoogle:
	case TypeBuiltin:
		if in.BaseURL != "" || (in.APIKey != nil && *in.APIKey != "") {
			return store.AIProvider{}, fmt.Errorf("%w: the builtin provider takes no base URL or API key", ErrInvalidSettings)
		}
	default:
		return store.AIProvider{}, fmt.Errorf("%w: unknown provider type %q", ErrInvalidSettings, in.Type)
	}
	if in.BaseURL != "" {
		u, err := url.Parse(in.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return store.AIProvider{}, fmt.Errorf("%w: the base URL must be an http or https URL without credentials", ErrInvalidSettings)
		}
	}
	if in.MonthlyTokenCap != nil && *in.MonthlyTokenCap < 0 {
		return store.AIProvider{}, fmt.Errorf("%w: the monthly token cap cannot be negative", ErrInvalidSettings)
	}
	if in.Caps.ContextTokens < 0 {
		return store.AIProvider{}, fmt.Errorf("%w: the context size cannot be negative", ErrInvalidSettings)
	}
	return store.AIProvider{
		ID: id, Type: in.Type, Name: name, BaseURL: in.BaseURL,
		Tools: in.Caps.Tools, JSONSchema: in.Caps.JSONSchema, Streaming: in.Caps.Streaming, ContextTokens: in.Caps.ContextTokens,
		MonthlyTokenCap: capOrZero(in.MonthlyTokenCap),
	}, nil
}

func capOrZero(c *int64) int64 {
	if c == nil {
		return 0
	}
	return *c
}
