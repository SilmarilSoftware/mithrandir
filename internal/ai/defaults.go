package ai

// The models the settings page suggests for each job, by provider preset
// and, for a local host, hardware tier. A suggestion is only shown: an
// admin picks it with one click, and nothing is ever picked or changed
// automatically. The table, its sources and when to revisit it are in
// docs/adr/0019-suggested-models.md.

// The hardware tiers of a local model host.
const (
	TierBasic    = "basic"
	TierStandard = "standard"
	TierLarge    = "large"
)

// Tier is how much a local model host can run. Its context window is what a
// new provider on that tier is set to; the settings page reads a saved
// provider's tier back from its context window.
type Tier struct {
	ID            string
	Label         string
	ContextTokens int
}

// Tiers returns the hardware tiers, smallest first.
func Tiers() []Tier {
	return []Tier{
		{TierBasic, "Basic: a CPU or a GPU with 4 GB", 4096},
		{TierStandard, "Standard: a GPU with 8 GB", 8192},
		{TierLarge, "Large: a GPU with 16 GB or more", 16384},
	}
}

// Suggestion is one row of the table: the model to suggest for a role on a
// preset's host. An empty Tier applies to every tier.
type Suggestion struct {
	Preset string
	Tier   string
	Role   string
	Model  string
}

// suggestions is the table. Every model is one whose licence allows
// commercial use (AGENTS.md, ADR 0015).
var suggestions = []Suggestion{
	// Qwen3 (Apache 2.0) calls tools and answers in JSON on Ollama.
	{"ollama", TierBasic, ModelRoleChat, "qwen3:1.7b"},
	{"ollama", TierBasic, ModelRoleCategorize, "qwen3:1.7b"},
	{"ollama", TierStandard, ModelRoleChat, "qwen3:4b"},
	{"ollama", TierStandard, ModelRoleCategorize, "qwen3:4b"},
	{"ollama", TierLarge, ModelRoleChat, "qwen3:8b"},
	{"ollama", TierLarge, ModelRoleCategorize, "qwen3:8b"},
	// ADR 0012: embeddinggemma until the Ollama benchmark run is recorded.
	{"ollama", "", ModelRoleEmbed, "embeddinggemma"},

	// Cloud hosts: a mid model for Chat, the small one for Categorize.
	{"anthropic", "", ModelRoleChat, "claude-sonnet-5-5"},
	{"anthropic", "", ModelRoleCategorize, "claude-haiku-5-5"},
	{"openai", "", ModelRoleChat, "gpt-6.2-sol"},
	{"openai", "", ModelRoleCategorize, "gpt-6-luna"},
	{"openai", "", ModelRoleEmbed, "text-embedding-3-small"},
	{"openrouter", "", ModelRoleChat, "openai/gpt-6.2-sol"},
	{"openrouter", "", ModelRoleCategorize, "openai/gpt-6-luna"},
	{"openrouter", "", ModelRoleEmbed, "openai/text-embedding-3-small"},
	{"google", "", ModelRoleChat, "gemini-3.8-flash"},
	{"google", "", ModelRoleCategorize, "gemini-3.5-flash-lite"},
	{"google", "", ModelRoleEmbed, "gemini-embedding-001"},
}

// Suggested is the model to suggest for each role, empty where there is none.
type Suggested struct {
	Chat       string
	Categorize string
	Embed      string
}

// SuggestedModels returns the models to suggest on a preset's host at a
// tier. Pass an empty tier for the rows that apply to every tier.
func SuggestedModels(preset, tier string) Suggested {
	var out Suggested
	for _, s := range suggestions {
		if s.Preset != preset || (s.Tier != "" && s.Tier != tier) {
			continue
		}
		switch s.Role {
		case ModelRoleChat:
			out.Chat = s.Model
		case ModelRoleCategorize:
			out.Categorize = s.Model
		case ModelRoleEmbed:
			out.Embed = s.Model
		}
	}
	return out
}

// HasTiers reports whether a preset's suggestions depend on the hardware
// tier, as a local host's do.
func HasTiers(preset string) bool {
	for _, s := range suggestions {
		if s.Preset == preset && s.Tier != "" {
			return true
		}
	}
	return false
}
