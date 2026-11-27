package index

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRecall(t *testing.T) {
	ranked := []string{"a", "b", "c", "d"}
	tests := []struct {
		name string
		want []string
		k    int
		out  float64
	}{
		{"all found", []string{"a", "c"}, 10, 1},
		{"half found", []string{"b", "z"}, 10, 0.5},
		{"found below k", []string{"d"}, 3, 0},
		{"none found", []string{"z"}, 10, 0},
		{"nothing wanted", nil, 10, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Recall(ranked, tt.want, tt.k); got != tt.out {
				t.Errorf("Recall(%v, %d) = %v, want %v", tt.want, tt.k, got, tt.out)
			}
		})
	}
}

func TestCosine(t *testing.T) {
	tests := []struct {
		a, b []float32
		want float64
	}{
		{[]float32{1, 0}, []float32{2, 0}, 1},
		{[]float32{1, 0}, []float32{0, 3}, 0},
		{[]float32{1, 0}, []float32{-1, 0}, -1},
		{[]float32{0, 0}, []float32{1, 1}, 0},
	}
	for _, tt := range tests {
		if got := Cosine(tt.a, tt.b); math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("Cosine(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

// wordEmbedder gives each text a vector counting a fixed list of words, so
// ranking follows shared words. It records the size of every call.
type wordEmbedder struct {
	words []string
	calls []int
	err   error
}

func (e *wordEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	if e.err != nil {
		return nil, e.err
	}
	e.calls = append(e.calls, len(texts))
	out := make([][]float32, len(texts))
	for i, text := range texts {
		v := make([]float32, len(e.words))
		for j, w := range e.words {
			v[j] = float32(strings.Count(strings.ToLower(text), w))
		}
		out[i] = v
	}
	return out, nil
}

// tick is a clock that moves one second each time it is read.
func tick() func() time.Time {
	t := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	return func() time.Time {
		t = t.Add(time.Second)
		return t
	}
}

func TestEvalRun(t *testing.T) {
	docs := []EvalDoc{
		{ID: "1", Item: Item{Title: "Nosferatu", Summary: "A vampire count."}},
		{ID: "2", Item: Item{Title: "Dracula", Summary: "Another vampire count."}},
		{ID: "3", Item: Item{Title: "Jaws", Summary: "A shark."}},
	}
	queries := []EvalQuery{
		{Query: "vampire", Want: []string{"1", "2"}},
		{Query: "shark", Want: []string{"3"}},
		{Query: "shark movies", Want: []string{"1"}},
	}
	emb := &wordEmbedder{words: []string{"vampire", "shark", "count"}}
	got, err := Eval{Embedder: emb, Now: tick(), K: 1, BatchSize: 2}.Run(context.Background(), docs, queries)
	if err != nil {
		t.Fatal(err)
	}

	// Documents go in batches of two, then one call per query.
	if want := []int{2, 1, 1, 1, 1}; !slices.Equal(emb.calls, want) {
		t.Errorf("embed calls = %v, want %v", emb.calls, want)
	}
	// At k=1: "vampire" finds one of two, "shark" finds Jaws, the last misses.
	if want := (0.5 + 1 + 0) / 3; math.Abs(got.Recall-want) > 1e-9 {
		t.Errorf("Recall = %v, want %v", got.Recall, want)
	}
	if got.Queries[0].Missed[0] != "2" || len(got.Queries[1].Missed) != 0 || got.Queries[2].Missed[0] != "1" {
		t.Errorf("Missed = %+v", got.Queries)
	}
	// The tick clock is read once before and once after each step.
	if got.IndexTime != time.Second || got.QueryTime != time.Second {
		t.Errorf("IndexTime, QueryTime = %v, %v, want 1s each", got.IndexTime, got.QueryTime)
	}
	// Three documents embedded in one tick of the clock.
	if got.Docs != 3 || got.DocsPerSecond() != 3 {
		t.Errorf("Docs, DocsPerSecond = %d, %v, want 3 and 3", got.Docs, got.DocsPerSecond())
	}
}

func TestDocsPerSecondWithoutTime(t *testing.T) {
	if got := (EvalResult{Docs: 5}).DocsPerSecond(); got != 0 {
		t.Errorf("DocsPerSecond with no index time = %v, want 0", got)
	}
}

func TestEvalRunFails(t *testing.T) {
	docs := []EvalDoc{{ID: "1", Item: Item{Title: "Jaws"}}}
	queries := []EvalQuery{{Query: "shark", Want: []string{"1"}}}
	emb := &wordEmbedder{err: errors.New("model not found")}
	_, err := Eval{Embedder: emb, Now: tick()}.Run(context.Background(), docs, queries)
	if err == nil || !strings.Contains(err.Error(), "model not found") {
		t.Fatalf("err = %v, want the embedder's error", err)
	}
}
