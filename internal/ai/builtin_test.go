package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// builtinModelDir is where `make model` puts the model files, which make
// test fetches first. MITHRANDIR_MODELS_BUILTIN_DIR points elsewhere.
func builtinModelDir() string {
	if dir := os.Getenv("MITHRANDIR_MODELS_BUILTIN_DIR"); dir != "" {
		return dir
	}
	return "../../models/granite-embedding-small-english-r2"
}

// builtinEmbedder loads the model once for every test in the package.
var builtinEmbedder = sync.OnceValues(func() (ai.Embedder, error) {
	s := &ai.Settings{BuiltinModelDir: builtinModelDir()}
	host, err := s.Connect(context.Background(), store.AIProvider{ID: "builtin", Type: ai.TypeBuiltin, Name: "Built in"})
	if err != nil {
		return nil, fmt.Errorf("%w (run make model)", err)
	}
	return host.Embedder(ai.BuiltinEmbedModel), nil
})

func loadBuiltin(tb testing.TB) ai.Embedder {
	tb.Helper()
	e, err := builtinEmbedder()
	if err != nil {
		tb.Fatal(err)
	}
	return e
}

func TestBuiltinModelNotInstalled(t *testing.T) {
	p := store.AIProvider{ID: "builtin", Type: ai.TypeBuiltin, Name: "Built in"}
	for _, dir := range []string{"", t.TempDir()} {
		if _, err := (&ai.Settings{BuiltinModelDir: dir}).Connect(context.Background(), p); !errors.Is(err, ai.ErrBuiltinNotInstalled) {
			t.Errorf("Connect with model dir %q = %v, want ErrBuiltinNotInstalled", dir, err)
		}
	}
}

// TestBuiltinEmbedderMatchesReference compares against vectors from ONNX
// Runtime (testdata/embeddings/builtin/reference.py). The short texts go in
// one batch, so texts of different lengths share padding; the last text is
// longer than the model reads and goes alone, to keep the race-detector run
// short.
func TestBuiltinEmbedderMatchesReference(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/embeddings/builtin/reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var refs []struct {
		Text   string    `json:"text"`
		Tokens int       `json:"tokens"`
		Vector []float32 `json:"vector"`
	}
	if err := json.Unmarshal(raw, &refs); err != nil {
		t.Fatal(err)
	}
	last := len(refs) - 1
	if refs[last].Tokens < 512 {
		t.Fatalf("the last reference text has %d tokens; want one the model must cut", refs[last].Tokens)
	}
	var texts []string
	for _, r := range refs[:last] {
		texts = append(texts, r.Text)
	}
	e := loadBuiltin(t)
	got, err := e.Embed(context.Background(), texts)
	if err != nil {
		t.Fatal(err)
	}
	long, err := e.Embed(context.Background(), []string{refs[last].Text})
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, long...)

	// More texts than one run of the network takes, in an order that is not
	// by length, come back in the order given.
	var mixed []string
	for i := range 3 * last {
		mixed = append(mixed, texts[(i*3)%last])
	}
	many, err := e.Embed(context.Background(), mixed)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range many {
		if cos := cosine(v, refs[(i*3)%last].Vector); cos < 0.999 {
			t.Errorf("text %d of %d in one call: cosine to its reference = %.4f, want >= 0.999", i, len(mixed), cos)
		}
	}

	if len(got) != len(refs) {
		t.Fatalf("got %d vectors, want %d", len(got), len(refs))
	}
	for i, r := range refs {
		if len(got[i]) != ai.BuiltinDimensions {
			t.Fatalf("vector %d has %d dimensions, want %d", i, len(got[i]), ai.BuiltinDimensions)
		}
		if cos := cosine(got[i], r.Vector); cos < 0.999 {
			t.Errorf("cosine to the reference for %.40q = %.4f, want >= 0.999", r.Text, cos)
		}
		if n := dot(got[i], got[i]); math.Abs(n-1) > 1e-3 {
			t.Errorf("vector %d has squared norm %.4f, want 1", i, n)
		}
	}
}

func TestBuiltinHost(t *testing.T) {
	s := &ai.Settings{BuiltinModelDir: builtinModelDir()}
	p := store.AIProvider{ID: "builtin", Type: ai.TypeBuiltin, Name: "Built in"}
	if !ai.CanEmbed(ai.TypeBuiltin) || ai.CanChat(ai.TypeBuiltin) {
		t.Errorf("CanEmbed, CanChat = %v, %v, want true, false", ai.CanEmbed(ai.TypeBuiltin), ai.CanChat(ai.TypeBuiltin))
	}
	host, err := s.Connect(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.Model(ai.BuiltinEmbedModel, ai.Capabilities{}).Chat(context.Background(), ai.Request{}); !errors.Is(err, ai.ErrChatUnsupported) {
		t.Errorf("Chat = %v, want ErrChatUnsupported", err)
	}
	if _, err := host.Embedder("nomic-embed-text").Embed(context.Background(), []string{"x"}); !errors.Is(err, ai.ErrInvalidSettings) {
		t.Errorf("Embed with another model = %v, want ErrInvalidSettings", err)
	}
	models, err := s.ListModels(context.Background(), p)
	if err != nil || len(models) != 1 || models[0].Name != ai.BuiltinEmbedModel {
		t.Errorf("ListModels = %v, %v, want only %s", models, err, ai.BuiltinEmbedModel)
	}
}

// BenchmarkBuiltinEmbed reports documents per second for batches of 32
// index documents of about 130 tokens, the index job's batch. Build with
// GOEXPERIMENT=simd for the speed the release image gets on amd64:
//
//	GOEXPERIMENT=simd go test -run '^$' -bench BuiltinEmbed ./internal/ai/
func BenchmarkBuiltinEmbed(b *testing.B) {
	e := loadBuiltin(b)
	doc := index.Document(index.Item{
		Title: "The General", Year: 1926, Studio: "United Artists",
		Genres:    []string{"Action", "Comedy", "War"},
		Labels:    []string{"Silent Era"},
		Directors: []string{"Buster Keaton", "Clyde Bruckman"},
		Actors:    []string{"Buster Keaton", "Marion Mack", "Glen Cavender", "Jim Farley", "Frederick Vroom"},
		Summary: "During the Civil War, a Southern railroad engineer is turned down by the army and called a coward by his sweetheart. " +
			"When Union spies steal his beloved locomotive with her still aboard, he gives chase alone, " +
			"through enemy lines and back again, to rescue both and warn the Confederate army of an attack.",
	})
	docs := make([]string, 32)
	for i := range docs {
		docs[i] = doc + strings.Repeat(" ", i) // distinct texts, same tokens
	}
	ctx := context.Background()
	for b.Loop() {
		if _, err := e.Embed(ctx, docs); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(docs)*b.N)/b.Elapsed().Seconds(), "docs/s")
}

func dot(a, b []float32) float64 {
	var sum float64
	for i := range a {
		sum += float64(a[i]) * float64(b[i])
	}
	return sum
}

func cosine(a, b []float32) float64 {
	na, nb := dot(a, a), dot(b, b)
	if na == 0 || nb == 0 {
		return 0
	}
	return dot(a, b) / math.Sqrt(na*nb)
}
