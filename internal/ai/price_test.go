package ai

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// quoteUsage picks one provider and model for every role.
type quoteUsage struct {
	fakeUsage
	p     store.AIProvider
	model string
}

func (f *quoteUsage) AIRoleProvider(context.Context, string) (store.AIProvider, string, error) {
	if f.model == "" {
		return store.AIProvider{}, "", store.ErrNotFound
	}
	return f.p, f.model, nil
}

func TestRoleQuote(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	recorded, err := os.ReadFile("../../testdata/providers/openrouter/models.json")
	if err != nil {
		t.Fatal(err)
	}
	var lists atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		lists.Add(1)
		_, _ = w.Write(recorded)
	}))
	t.Cleanup(srv.Close)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	quote := func(s *Settings, p store.AIProvider, model string) RoleQuote {
		t.Helper()
		s.Usage = &quoteUsage{p: p, model: model}
		q, err := s.RoleQuote(ctx, ModelRoleCategorize)
		if err != nil {
			t.Fatal(err)
		}
		return q
	}

	// An Anthropic provider takes its price from the preset.
	s := &Settings{HTTPClient: srv.Client(), Clock: func() time.Time { return now }}
	q := quote(s, store.AIProvider{ID: "a", Type: TypeAnthropic, ContextTokens: 200000}, "claude-sonnet-5-5")
	if q.ContextTokens != 200000 || q.Price == nil || *q.Price != (Price{Input: 2, Output: 10}) {
		t.Errorf("anthropic quote = %+v %v", q, q.Price)
	}
	if q := quote(s, store.AIProvider{ID: "a", Type: TypeAnthropic}, "claude-unknown"); q.Price != nil {
		t.Errorf("unknown anthropic model price = %v, want none", *q.Price)
	}

	// An OpenRouter provider takes it from the model list, which is asked
	// once an hour.
	or := store.AIProvider{ID: "or", Type: TypeOpenAICompatible, BaseURL: srv.URL + "/api/v1"}
	q = quote(s, or, "qwen/qwen3-8b")
	if q.Price == nil || *q.Price != (Price{Input: 0.035, Output: 0.138}) {
		t.Errorf("openrouter quote = %+v", q)
	}
	quote(s, or, "qwen/qwen3-8b")
	if lists.Load() != 1 {
		t.Errorf("model list asked %d times, want once while cached", lists.Load())
	}
	now = now.Add(priceTTL)
	quote(s, or, "qwen/qwen3-8b")
	if lists.Load() != 2 {
		t.Errorf("model list asked %d times, want again after an hour", lists.Load())
	}

	// A local provider has no price, and a host that fails leaves it unknown.
	if q := quote(s, store.AIProvider{ID: "o", Type: TypeOllama, BaseURL: srv.URL}, "llama3"); q.Price != nil {
		t.Errorf("ollama price = %v, want none", *q.Price)
	}
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	if q := quote(s, store.AIProvider{ID: "x", Type: TypeOpenAICompatible, BaseURL: broken.URL}, "m"); q.Price != nil {
		t.Errorf("failed host price = %v, want none", *q.Price)
	}

	s.Usage = &quoteUsage{}
	if _, err := s.RoleQuote(ctx, ModelRoleCategorize); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no model picked: err = %v, want ErrNotFound", err)
	}
}

func TestPriceCost(t *testing.T) {
	t.Parallel()
	if got := (Price{Input: 2, Output: 10}).Cost(500_000, 100_000); got != 2 {
		t.Errorf("cost = %v, want 2", got)
	}
}

// Cached input is priced apart: a read at a tenth of the input price, a
// write at 1.25 times it, and only the rest at the full price.
func TestPriceUsageCost(t *testing.T) {
	t.Parallel()
	p := Price{Input: 1, Output: 5}
	for _, tc := range []struct {
		name string
		u    Usage
		want float64
	}{
		{"no cache", Usage{InputTokens: 1_000_000, OutputTokens: 100_000}, 1.5},
		{"cache read", Usage{InputTokens: 1_000_000, CacheReadTokens: 1_000_000}, 0.1},
		{"cache write", Usage{InputTokens: 1_000_000, CacheWriteTokens: 1_000_000}, 1.25},
		{"mixed", Usage{InputTokens: 1_000_000, CacheReadTokens: 800_000, CacheWriteTokens: 100_000, OutputTokens: 20_000}, 0.1 + 0.08 + 0.125 + 0.1},
		{"cached counts larger than the input", Usage{InputTokens: 10, CacheReadTokens: 1_000_000}, 0.1},
	} {
		if got := p.UsageCost(tc.u); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: cost = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A failed model list is remembered for a minute, not an hour, so one
// transient failure does not hide the price for long.
func TestRoleQuoteRetriesFailedPriceLookup(t *testing.T) {
	t.Parallel()
	recorded, err := os.ReadFile("../../testdata/providers/openrouter/models.json")
	if err != nil {
		t.Fatal(err)
	}
	var lists atomic.Int32
	var failing atomic.Bool
	failing.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		lists.Add(1)
		if failing.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write(recorded)
	}))
	t.Cleanup(srv.Close)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	or := store.AIProvider{ID: "or", Type: TypeOpenAICompatible, BaseURL: srv.URL + "/api/v1"}
	s := &Settings{
		HTTPClient: srv.Client(),
		Clock:      func() time.Time { return now },
		Usage:      &quoteUsage{p: or, model: "qwen/qwen3-8b"},
	}
	quote := func() RoleQuote {
		t.Helper()
		q, err := s.RoleQuote(context.Background(), ModelRoleCategorize)
		if err != nil {
			t.Fatal(err)
		}
		return q
	}

	if q := quote(); q.Price != nil {
		t.Fatalf("price while host fails = %v, want none", *q.Price)
	}
	failing.Store(false)
	now = now.Add(priceFailTTL - time.Second)
	if q := quote(); q.Price != nil || lists.Load() != 1 {
		t.Errorf("within the retry wait: price %v, lists %d; want none, 1", q.Price, lists.Load())
	}
	now = now.Add(time.Second)
	q := quote()
	if q.Price == nil || *q.Price != (Price{Input: 0.035, Output: 0.138}) || lists.Load() != 2 {
		t.Errorf("after the retry wait: price %v, lists %d; want qwen price, 2", q.Price, lists.Load())
	}
}
