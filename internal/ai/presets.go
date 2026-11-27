package ai

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// How a preset's host lists its models (see ListModels).
const (
	ModelListOpenAI    = "openai"    // GET {baseUrl}/models
	ModelListOllama    = "ollama"    // GET {baseUrl}/api/tags
	ModelListAnthropic = "anthropic" // GET {baseUrl}/v1/models
	ModelListNone      = "none"      // the admin types a model name
)

// Preset is a common host an admin can pick instead of filling in a
// provider by hand. Presets are data (presets.json), so adding a host is a
// change to that file, not to code.
type Preset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	BaseURL string `json:"baseUrl"`
	// AuthHeader is how the API key is sent, such as "Authorization: Bearer",
	// or empty when the host takes no key. The provider type decides the
	// header on the wire; this says it to the admin.
	AuthHeader  string `json:"authHeader"`
	ModelList   string `json:"modelList"`
	KeyRequired bool   `json:"keyRequired"`
	// Supported is false for a host Mithrandir cannot call yet.
	Supported bool `json:"supported"`
	// Capabilities are what the host's current models typically support,
	// filled into a new provider's flags. Zero context means it varies by
	// model.
	Capabilities PresetCapabilities `json:"capabilities"`
	// Prices are what the host charges per model, for cost estimates. A
	// model without one has no known price unless the host's model list
	// reports it.
	Prices map[string]Price `json:"prices,omitempty"`
	Note   string           `json:"note,omitempty"`
	// Roles are the only roles the host can serve, such as just Embed for
	// Voyage AI. Empty means every role its type can serve.
	Roles []string `json:"roles,omitempty"`
	// SuggestedModel is the model to suggest for the host, for one that
	// cannot list its models.
	SuggestedModel string `json:"suggestedModel,omitempty"`
	// NullEncodingFormat sends encoding_format null on embedding requests
	// instead of the "float" Genkit sends: Voyage AI lists only null and
	// base64.
	NullEncodingFormat bool `json:"nullEncodingFormat,omitempty"`
}

// PresetCapabilities are a preset's default capability flags.
type PresetCapabilities struct {
	Tools         bool `json:"tools"`
	JSONSchema    bool `json:"jsonSchema"`
	Streaming     bool `json:"streaming"`
	ContextTokens int  `json:"contextTokens"`
}

//go:embed presets.json
var presetsJSON []byte

// Presets returns the shipped provider presets, in display order.
func Presets() ([]Preset, error) {
	var ps []Preset
	if err := json.Unmarshal(presetsJSON, &ps); err != nil {
		return nil, fmt.Errorf("read provider presets: %w", err)
	}
	return ps, nil
}

// PresetFor returns the preset a stored provider was made from: the one with
// its type and base URL. A provider filled in by hand matches none.
func PresetFor(p store.AIProvider) (Preset, bool) {
	ps, err := Presets()
	if err != nil {
		return Preset{}, false
	}
	trim := func(u string) string { return strings.TrimRight(u, "/") }
	for _, x := range ps {
		if x.Type == p.Type && x.BaseURL != "" && trim(x.BaseURL) == trim(p.BaseURL) {
			return x, true
		}
	}
	return Preset{}, false
}

// ServesRole reports whether p can be picked for role: Anthropic has no
// embedding models, the builtin provider has only one, and a preset can
// limit its host to some roles.
func ServesRole(p store.AIProvider, role string) bool {
	if role == ModelRoleEmbed && !CanEmbed(p.Type) {
		return false
	}
	if role != ModelRoleEmbed && !CanChat(p.Type) {
		return false
	}
	if x, ok := PresetFor(p); ok && len(x.Roles) > 0 {
		return slices.Contains(x.Roles, role)
	}
	return true
}
