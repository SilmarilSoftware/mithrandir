package ai

import (
	_ "embed"
	"encoding/json"
	"fmt"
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
