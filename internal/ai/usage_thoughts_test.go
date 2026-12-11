package ai

import (
	"testing"

	gai "github.com/firebase/genkit/go/ai"
)

// Gemini and OpenAI report thinking apart from the reply and bill it as
// output, so it counts toward caps and cost.
func TestTotalUsageCountsThinkingAsOutput(t *testing.T) {
	t.Parallel()
	resp := &gai.ModelResponse{Usage: &gai.GenerationUsage{InputTokens: 14, OutputTokens: 1, ThoughtsTokens: 22, CachedContentTokens: 4}}
	if got, want := totalUsage(resp), (Usage{InputTokens: 14, OutputTokens: 23, CacheReadTokens: 4}); got != want {
		t.Errorf("totalUsage = %+v, want %+v", got, want)
	}
}
