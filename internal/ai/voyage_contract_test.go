package ai_test

import (
	"context"
	"crypto/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// The Voyage contract suite runs a provider saved from the Voyage preset
// against recorded Voyage API responses in testdata/providers/voyage. With
// MITHRANDIR_CONTRACT_VOYAGE_KEY set it calls the live API instead, and with
// MITHRANDIR_CONTRACT_RECORD=1 as well it rewrites the recording.
const envVoyageKey = "MITHRANDIR_CONTRACT_VOYAGE_KEY"

func TestContractVoyageEmbed(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "providers", "voyage", strings.TrimPrefix(t.Name(), "TestContractVoyage")+".json")
	key := "test-key"
	var replay *replayer
	hc := &http.Client{}
	if live := os.Getenv(envVoyageKey); live != "" {
		key = live
		if os.Getenv(envContractRecord) == "1" {
			hc.Transport = newLiveRecorder(t, path)
		}
	} else {
		replay = newReplayer(t, path, "Authorization")
		hc.Transport = replay
	}

	var voyage ai.Preset
	ps, err := ai.Presets()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.ID == "voyage" {
			voyage = p
		}
	}
	if voyage.ID == "" {
		t.Fatal("no voyage preset")
	}

	sealer, err := seal.New(make([]byte, seal.KeySize), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s := &ai.Settings{Sealer: sealer, HTTPClient: hc}
	p := store.AIProvider{ID: "voyage-1", Type: voyage.Type, Name: voyage.Name, BaseURL: voyage.BaseURL}
	if p.APIKeySealed, err = sealer.Seal([]byte(key), ai.APIKeyAD(p.ID)); err != nil {
		t.Fatal(err)
	}
	host, err := s.Connect(context.Background(), p)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	texts := []string{
		"The General (1926). A train engineer chases the Union spies who stole his locomotive.",
		"a silent comedy about a stolen train",
	}
	vecs, err := host.Embedder(voyage.SuggestedModel).Embed(context.Background(), texts)
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vecs) != len(texts) {
		t.Fatalf("got %d vectors for %d texts", len(vecs), len(texts))
	}
	for i, v := range vecs {
		if len(v) == 0 || len(v) != len(vecs[0]) {
			t.Errorf("vector %d has %d dimensions, want the same non-zero size as the first (%d)", i, len(v), len(vecs[0]))
		}
	}

	if replay == nil {
		return
	}
	sent := replay.requests()
	if len(sent) != 1 {
		t.Fatalf("sent %d requests, want 1", len(sent))
	}
	// Voyage lists only null and base64 for encoding_format; Genkit sends
	// "float" to every other OpenAI-compatible host.
	if f, ok := sent[0]["encoding_format"]; ok && f != nil {
		t.Errorf("encoding_format = %v, want null or absent for Voyage", f)
	}
	if sent[0]["model"] != "voyage-4-lite" {
		t.Errorf("model = %v, want voyage-4-lite", sent[0]["model"])
	}
}
