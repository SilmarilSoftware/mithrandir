package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestPresets(t *testing.T) {
	t.Parallel()
	ps, err := Presets()
	if err != nil {
		t.Fatal(err)
	}
	// What each type's client sends and how it lists models, so a preset
	// cannot describe its host differently from how Mithrandir calls it.
	authFor := map[string][]string{
		TypeOpenAICompatible: {"Authorization: Bearer"},
		TypeOllama:           {"", "Authorization: Bearer"},
		TypeAnthropic:        {"X-Api-Key"},
		TypeGoogle:           {"X-Goog-Api-Key"},
	}
	listFor := map[string]string{
		TypeOpenAICompatible: ModelListOpenAI,
		TypeOllama:           ModelListOllama,
		TypeAnthropic:        ModelListAnthropic,
		TypeGoogle:           ModelListNone,
	}
	byID := map[string]Preset{}
	for _, p := range ps {
		if _, dup := byID[p.ID]; dup || p.ID == "" {
			t.Errorf("preset id %q is empty or repeated", p.ID)
		}
		byID[p.ID] = p
		if _, err := (ProviderSettings{Type: p.Type, Name: p.Name, BaseURL: p.BaseURL}).provider("x"); err != nil {
			t.Errorf("preset %s is not valid provider settings: %v", p.ID, err)
		}
		if want, ok := authFor[p.Type]; !ok || !slices.Contains(want, p.AuthHeader) {
			t.Errorf("preset %s auth header %q, want one of %q", p.ID, p.AuthHeader, want)
		}
		if p.ModelList != listFor[p.Type] {
			t.Errorf("preset %s lists models by %q, want %q", p.ID, p.ModelList, listFor[p.Type])
		}
		if p.BaseURL == "" {
			t.Errorf("preset %s has no base URL to fill in", p.ID)
		}
		if p.KeyRequired != (p.AuthHeader != "" && p.Type != TypeOllama) {
			t.Errorf("preset %s keyRequired = %v; cloud hosts need a key, local servers do not", p.ID, p.KeyRequired)
		}
		if c := p.Capabilities; c.ContextTokens < 0 || (p.Type == TypeAnthropic && (!c.Tools || c.ContextTokens == 0)) {
			t.Errorf("preset %s capabilities %+v are not sensible defaults", p.ID, c)
		}
		if p.Supported == (p.Type == TypeGoogle) {
			t.Errorf("preset %s supported = %v; only Google is not supported yet", p.ID, p.Supported)
		}
	}
	for id, typ := range map[string]string{"openai": TypeOpenAICompatible, "openrouter": TypeOpenAICompatible, "google": TypeGoogle} {
		if byID[id].Type != typ {
			t.Errorf("preset %s type = %q, want %q", id, byID[id].Type, typ)
		}
	}
	if byID["google"].Note == "" {
		t.Error("the Google preset should say why it is not supported")
	}
}

func TestListModelsReportedCapabilities(t *testing.T) {
	t.Parallel()
	recorded, err := os.ReadFile("../../testdata/providers/openrouter/models.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(recorded)
	}))
	t.Cleanup(srv.Close)

	s := &Settings{HTTPClient: srv.Client()}
	got, err := s.ListModels(context.Background(), store.AIProvider{Type: TypeOpenAICompatible, BaseURL: srv.URL + "/api/v1"})
	if err != nil {
		t.Fatal(err)
	}
	want := []ModelInfo{
		{Name: "meta-llama/llama-3.2-3b-instruct", Caps: &Capabilities{Tools: true, ContextTokens: 131072}, Price: &Price{Input: 0.003, Output: 0.006}},
		{Name: "qwen/qwen3-8b", Caps: &Capabilities{Tools: true, JSONSchema: true, ContextTokens: 40960}, Price: &Price{Input: 0.035, Output: 0.138}},
		{Name: "sao10k/l3-euryale-70b", Caps: &Capabilities{ContextTokens: 8192}, Price: &Price{Input: 1.48, Output: 1.48}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("models = %+v, want %+v", deref(got), deref(want))
	}
}

func deref(ms []ModelInfo) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.Name + " <nil>"
		if m.Caps != nil {
			out[i] = fmt.Sprintf("%s %+v", m.Name, *m.Caps)
		}
		if m.Price != nil {
			out[i] += fmt.Sprintf(" %+v", *m.Price)
		}
	}
	return out
}
