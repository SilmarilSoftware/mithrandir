package ai

import (
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestSuggestions(t *testing.T) {
	t.Parallel()
	ps, err := Presets()
	if err != nil {
		t.Fatal(err)
	}
	presets := map[string]Preset{}
	for _, p := range ps {
		presets[p.ID] = p
	}
	tiers := map[string]Tier{}
	for _, x := range Tiers() {
		tiers[x.ID] = x
		// Auto-categorize needs a 4k-token window (the settings page says so).
		if x.ContextTokens < 4096 {
			t.Errorf("tier %s has a %d-token context, want at least 4096", x.ID, x.ContextTokens)
		}
	}

	type key struct{ preset, tier, role string }
	seen := map[key]bool{}
	for _, s := range suggestions {
		k := key{s.Preset, s.Tier, s.Role}
		if seen[k] || s.Model == "" {
			t.Errorf("suggestion %+v is repeated or names no model", s)
		}
		seen[k] = true
		p, ok := presets[s.Preset]
		if !ok || !p.Supported {
			t.Errorf("suggestion %+v names a preset Mithrandir cannot call", s)
			continue
		}
		if _, ok := tiers[s.Tier]; s.Tier != "" && !ok {
			t.Errorf("suggestion %+v names an unknown tier", s)
		}
		// The role must be one the provider serves, and the adapter must be
		// able to run the job: tool calls for Chat, structured output (native
		// or asked for in the prompt) for Categorize, embeddings for Embed.
		if !ServesRole(store.AIProvider{Type: p.Type, BaseURL: p.BaseURL}, s.Role) {
			t.Errorf("suggestion %+v names a role %s does not serve", s, p.ID)
		}
		switch s.Role {
		case ModelRoleChat:
			if !p.Capabilities.Tools {
				t.Errorf("suggestion %+v: %s has no tool calls for Chat", s, p.ID)
			}
		case ModelRoleCategorize:
			if !CanChat(p.Type) {
				t.Errorf("suggestion %+v: %s has no chat model for Categorize", s, p.ID)
			}
		case ModelRoleEmbed:
			if !CanEmbed(p.Type) {
				t.Errorf("suggestion %+v: %s has no embedding models", s, p.ID)
			}
		default:
			t.Errorf("suggestion %+v names an unknown role", s)
		}
		// A priced host's suggestion must be a model it prices, so the
		// suggestion and the cost estimate cannot drift apart.
		if len(p.Prices) > 0 {
			if _, ok := p.Prices[s.Model]; !ok {
				t.Errorf("suggestion %+v is not in %s's price table", s, p.ID)
			}
		}
	}

	// Ollama suggests Chat and Categorize on every tier, and a cloud host
	// that chats suggests both, so no added provider leaves a job blank.
	for _, x := range Tiers() {
		got := SuggestedModels("ollama", x.ID)
		if got.Chat == "" || got.Categorize == "" || got.Embed == "" {
			t.Errorf("ollama %s suggests %+v, want every role", x.ID, got)
		}
	}
	for _, id := range []string{"anthropic", "openai", "openrouter"} {
		if got := SuggestedModels(id, ""); got.Chat == "" || got.Categorize == "" {
			t.Errorf("%s suggests %+v, want Chat and Categorize", id, got)
		}
	}
	if got := SuggestedModels("ollama", ""); got.Chat != "" || got.Embed == "" {
		t.Errorf("ollama with no tier suggests %+v, want only the untiered Embed", got)
	}
	if got := SuggestedModels("ollama", TierStandard); got == SuggestedModels("ollama", TierBasic) {
		t.Errorf("standard and basic tiers both suggest %+v, want a larger model", got)
	}
	if !HasTiers("ollama") || HasTiers("anthropic") {
		t.Errorf("HasTiers(ollama), HasTiers(anthropic) = %v, %v, want true, false", HasTiers("ollama"), HasTiers("anthropic"))
	}
}
