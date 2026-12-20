package chat

import (
	"strings"
	"testing"
)

// The model must use aliases in tool calls only: a reply that names films
// as "Ponyo (8)" shows the user numbers they never chose.
func TestSystemPromptKeepsAliasesInToolCalls(t *testing.T) {
	for _, want := range []string{
		"never name an item you have not seen in a tool result",
		"Use aliases only in tool calls",
		"in your reply, name movies by title",
	} {
		if !strings.Contains(SystemPrompt, want) {
			t.Errorf("SystemPrompt does not say %q", want)
		}
	}
	if strings.Contains(SystemPrompt, "name items by alias") {
		t.Error("SystemPrompt still tells the model to name items by alias")
	}
}
