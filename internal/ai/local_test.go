package ai

import (
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestRunsLocally(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		typ, baseURL string
		want         bool
	}{
		{TypeBuiltin, "", true},
		{TypeOllama, "http://localhost:11434", true},
		{TypeOllama, "http://127.0.0.1:11434", true},
		{TypeOllama, "http://[::1]:11434", true},
		{TypeOllama, "http://192.168.1.20:11434", true},
		{TypeOllama, "http://10.0.0.5:11434", true},
		{TypeOllama, "http://ollama:11434", true},
		{TypeOllama, "http://azeroth:11434/", true},
		{TypeOpenAICompatible, "http://lmstudio.local:1234/v1", true},
		{TypeOpenAICompatible, "http://gpu.home.arpa/v1", true},
		{TypeOpenAICompatible, "http://vllm.lan./v1", true},
		{TypeOpenAICompatible, "http://app.localhost/v1", true},
		{TypeOpenAICompatible, "https://openrouter.ai/api/v1", false},
		{TypeOpenAICompatible, "https://api.openai.com/v1", false},
		{TypeOpenAICompatible, "https://llm.example.com/v1", false},
		{TypeOpenAICompatible, "http://8.8.8.8/v1", false},
		{TypeOllama, "https://ollama.example.com", false},
		{TypeAnthropic, "", false},
		{TypeGoogle, "", false},
		{TypeOpenAICompatible, "", false},
		{TypeOpenAICompatible, "::not a url", false},
	} {
		p := store.AIProvider{Type: tc.typ, BaseURL: tc.baseURL}
		if got := RunsLocally(p); got != tc.want {
			t.Errorf("RunsLocally(%s %q) = %v, want %v", tc.typ, tc.baseURL, got, tc.want)
		}
	}
}
