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
	listFor := map[string][]string{
		TypeOpenAICompatible: {ModelListOpenAI},
		TypeOllama:           {ModelListOllama},
		TypeAnthropic:        {ModelListAnthropic},
		TypeGoogle:           {ModelListGoogle},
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
		if !slices.Contains(listFor[p.Type], p.ModelList) {
			t.Errorf("preset %s lists models by %q, want one of %q", p.ID, p.ModelList, listFor[p.Type])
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
		if !p.Supported {
			t.Errorf("preset %s is not supported", p.ID)
		}
	}
	for id, typ := range map[string]string{"openai": TypeOpenAICompatible, "openrouter": TypeOpenAICompatible, "google": TypeGoogle} {
		if byID[id].Type != typ {
			t.Errorf("preset %s type = %q, want %q", id, byID[id].Type, typ)
		}
	}
}

func TestPresetFor(t *testing.T) {
	t.Parallel()
	openrouter := store.AIProvider{Type: TypeOpenAICompatible, BaseURL: "https://openrouter.ai/api/v1/"}
	if p, ok := PresetFor(openrouter); !ok || p.ID != "openrouter" {
		t.Errorf("PresetFor(openrouter) = %q %v, want the openrouter preset", p.ID, ok)
	}
	if _, ok := PresetFor(store.AIProvider{Type: TypeOpenAICompatible, BaseURL: "http://localhost:1234/v1"}); ok {
		t.Error("a custom server matched a preset")
	}
	if _, ok := PresetFor(store.AIProvider{Type: TypeOllama, BaseURL: "https://openrouter.ai/api/v1"}); ok {
		t.Error("a provider of another type matched the openrouter preset by URL")
	}
}

func TestParallelCalls(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		p    store.AIProvider
		want int
	}{
		{"anthropic preset", store.AIProvider{Type: TypeAnthropic, BaseURL: "https://api.anthropic.com/"}, 4},
		{"openrouter preset", store.AIProvider{Type: TypeOpenAICompatible, BaseURL: "https://openrouter.ai/api/v1"}, 4},
		{"google preset", store.AIProvider{Type: TypeGoogle, BaseURL: "https://generativelanguage.googleapis.com"}, 4},
		{"ollama preset", store.AIProvider{Type: TypeOllama, BaseURL: "http://localhost:11434"}, 1},
		{"ollama elsewhere", store.AIProvider{Type: TypeOllama, BaseURL: "http://ollama:11434"}, 1},
		{"server filled in by hand", store.AIProvider{Type: TypeOpenAICompatible, BaseURL: "http://localhost:1234/v1"}, 1},
		{"ollama at a cloud preset's URL", store.AIProvider{Type: TypeOllama, BaseURL: "https://openrouter.ai/api/v1"}, 1},
	} {
		if got := ParallelCalls(tc.p); got != tc.want {
			t.Errorf("%s: ParallelCalls = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestServesRole(t *testing.T) {
	t.Parallel()
	claude := store.AIProvider{Type: TypeAnthropic}
	builtin := store.AIProvider{Type: TypeBuiltin}
	local := store.AIProvider{Type: TypeOpenAICompatible, BaseURL: "http://localhost:1234/v1"}
	for _, tc := range []struct {
		p    store.AIProvider
		role string
		want bool
	}{
		{builtin, ModelRoleEmbed, true},
		{builtin, ModelRoleChat, false},
		{builtin, ModelRoleCategorize, false},
		{claude, ModelRoleChat, true},
		{claude, ModelRoleEmbed, false},
		{local, ModelRoleChat, true},
		{local, ModelRoleEmbed, true},
	} {
		if got := ServesRole(tc.p, tc.role); got != tc.want {
			t.Errorf("ServesRole(%s %s, %s) = %v, want %v", tc.p.Type, tc.p.BaseURL, tc.role, got, tc.want)
		}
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

func TestListModelsGoogle(t *testing.T) {
	t.Parallel()
	recorded, err := os.ReadFile("../../testdata/providers/google/models.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" || r.URL.Query().Get("pageSize") != "1000" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(recorded)
	}))
	t.Cleanup(srv.Close)

	s := &Settings{HTTPClient: srv.Client()}
	got, err := s.ListModels(context.Background(), store.AIProvider{Type: TypeGoogle, BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	// The recorded list (2026-12-10) has 68 models; speech, image, music,
	// live audio and agent models are left out.
	var names []string
	for _, m := range got {
		names = append(names, m.Name)
	}
	for _, want := range []string{"gemini-3.5-flash-lite", "gemini-3.8-flash", "gemini-4-hydrogen", "gemini-embedding-001", "gemma-4-31b-it"} {
		if !slices.Contains(names, want) {
			t.Errorf("models = %q, want %s", names, want)
		}
	}
	for _, not := range []string{"gemini-3.8-flash-tts", "gemini-3-pro-image", "gemini-nano-banana-3", "lyria-3.5", "aqa", "gemini-3.1-flash-live-preview", "deep-research-preview-04-2026"} {
		if slices.Contains(names, not) {
			t.Errorf("models = %q, want no %s", names, not)
		}
	}
	if len(names) != 25 {
		t.Errorf("got %d models, want 25", len(names))
	}
}
