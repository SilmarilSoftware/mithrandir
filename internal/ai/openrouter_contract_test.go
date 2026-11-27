package ai_test

import (
	"context"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
)

// The OpenRouter contract suite runs the OpenRouter preset against recorded
// responses in testdata/providers/openrouter on every test run. With
// MITHRANDIR_CONTRACT_OPENROUTER_KEY set it calls the live API instead, and
// with MITHRANDIR_CONTRACT_RECORD=1 as well it rewrites the recordings.
const (
	envOpenRouterKey = "MITHRANDIR_CONTRACT_OPENROUTER_KEY"

	openRouterEmbedModel = "openai/text-embedding-3-small"
	openRouterEmbedDims  = 1536
)

type openRouterTarget struct {
	provider *ai.Provider
	// replay is nil against the live API.
	replay *replayer
}

func (o openRouterTarget) sent() []map[string]any {
	if o.replay == nil {
		return nil
	}
	return o.replay.requests()
}

// newOpenRouterTarget builds a provider from the OpenRouter preset, pointed
// at the recording for the running test or at the live API when a key is set.
func newOpenRouterTarget(t *testing.T) openRouterTarget {
	t.Helper()
	presets, err := ai.Presets()
	if err != nil {
		t.Fatal(err)
	}
	var preset ai.Preset
	for _, p := range presets {
		if p.ID == "openrouter" {
			preset = p
		}
	}
	if preset.ID == "" || preset.Type != ai.TypeOpenAICompatible {
		t.Fatalf("no OpenAI-compatible openrouter preset in %+v", presets)
	}
	path := filepath.Join("..", "..", "testdata", "providers", "openrouter", strings.TrimPrefix(t.Name(), "TestContractOpenRouter")+".json")
	cfg := ai.OpenAICompatibleConfig{Name: "openrouter", BaseURL: preset.BaseURL, APIKey: "test-key"}
	var target openRouterTarget
	if live := os.Getenv(envOpenRouterKey); live != "" {
		cfg.APIKey = live
		if os.Getenv(envContractRecord) == "1" {
			cfg.HTTPClient = &http.Client{Transport: newLiveRecorder(t, path)}
		}
	} else {
		target.replay = newReplayer(t, path, "Authorization")
		cfg.HTTPClient = &http.Client{Transport: target.replay}
	}
	p, err := ai.NewOpenAICompatible(context.Background(), cfg)
	if err != nil {
		t.Fatalf("NewOpenAICompatible: %v", err)
	}
	target.provider = p
	return target
}

func TestContractOpenRouterEmbed(t *testing.T) {
	o := newOpenRouterTarget(t)
	texts := []string{
		"The General (1926): a Civil War train chase starring Buster Keaton.",
		"Spirited Away (2001): a girl works in a bathhouse for spirits.",
	}
	vecs, err := o.provider.Embedder(openRouterEmbedModel).Embed(context.Background(), texts)
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vecs) != len(texts) {
		t.Fatalf("got %d vectors, want %d", len(vecs), len(texts))
	}
	for i, v := range vecs {
		if len(v) != openRouterEmbedDims {
			t.Errorf("vector %d has %d dimensions, want %d", i, len(v), openRouterEmbedDims)
		}
		var norm float64
		for _, x := range v {
			norm += float64(x) * float64(x)
		}
		if norm == 0 || math.IsNaN(norm) {
			t.Errorf("vector %d has norm² %v, want a real vector", i, norm)
		}
	}
	if sent := o.sent(); sent != nil {
		if len(sent) != 1 {
			t.Fatalf("sent %d requests, want one batch", len(sent))
		}
		body := sent[0]
		if body["model"] != openRouterEmbedModel {
			t.Errorf("model = %v, want %s", body["model"], openRouterEmbedModel)
		}
		if in, _ := body["input"].([]any); len(in) != len(texts) || in[0] != texts[0] || in[1] != texts[1] {
			t.Errorf("input = %v, want both texts in order", body["input"])
		}
		if body["encoding_format"] != "float" {
			t.Errorf("encoding_format = %v, want float", body["encoding_format"])
		}
	}
}
