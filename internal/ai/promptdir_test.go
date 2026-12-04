package ai_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
)

// Genkit loads ./prompts from the working directory unless told otherwise,
// and panics when it cannot read it. In the image the working directory is
// the distroless /home/nonroot, which another user (Unraid's --user 99:100)
// cannot read, so every provider build panicked. Mithrandir keeps no prompt
// files on disk, so building a provider must not touch the working directory.
func TestProvidersIgnoreTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	// A symlink to itself: any stat of ./prompts fails with a loop error,
	// as an unreadable directory does, even when the tests run as root.
	if err := os.Symlink(filepath.Join(dir, "prompts"), filepath.Join(dir, "prompts")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	ctx := context.Background()
	tests := []struct {
		name  string
		build func() error
	}{
		{"openai-compatible", func() error {
			_, err := ai.NewOpenAICompatible(ctx, ai.OpenAICompatibleConfig{Name: "local", BaseURL: "http://127.0.0.1:1/v1"})
			return err
		}},
		{"anthropic", func() error {
			_, err := ai.NewAnthropic(ctx, ai.AnthropicConfig{APIKey: "test", BaseURL: "http://127.0.0.1:1"})
			return err
		}},
		{"ollama", func() error {
			_, err := ai.NewOllama(ctx, ai.OllamaConfig{BaseURL: "http://127.0.0.1:1"})
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("building the provider panicked: %v", r)
				}
			}()
			if err := tt.build(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
