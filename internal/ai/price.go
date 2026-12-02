package ai

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Price is what a model charges, in US dollars per million tokens.
type Price struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
}

// Prompt cache rates, as multiples of the input price: Anthropic bills a
// cache read at a tenth of it and a write with the 5-minute lifetime at 1.25
// times it (docs/adr/0026-anthropic-prompt-caching.md).
const (
	cacheReadRate  = 0.1
	cacheWriteRate = 1.25
)

// Cost is what tokens in and out cost at p, in US dollars, with no input
// read from or written to a prompt cache.
func (p Price) Cost(in, out int) float64 {
	return p.UsageCost(Usage{InputTokens: in, OutputTokens: out})
}

// UsageCost is what u costs at p, in US dollars: cached input at the cache
// rates and the rest of the input at the input price.
func (p Price) UsageCost(u Usage) float64 {
	read, write := max(u.CacheReadTokens, 0), max(u.CacheWriteTokens, 0)
	plain := max(u.InputTokens-read-write, 0)
	in := float64(plain) + cacheReadRate*float64(read) + cacheWriteRate*float64(write)
	return (in*p.Input + float64(max(u.OutputTokens, 0))*p.Output) / 1e6
}

// RoleQuote is what an estimate of a role's calls needs to know about its
// model: its context window and, when known, its price.
type RoleQuote struct {
	// ContextTokens is the provider's configured window, or zero if unknown.
	ContextTokens int
	// Price is nil when no price is known, as for a local model.
	Price *Price
}

// priceTTL is how long a host's listed prices are reused.
const priceTTL = time.Hour

// priceFailTTL is how long a failed model list is remembered before the host
// is asked again: long enough that a polling page does not ask a broken host
// on every poll, short enough that one transient failure soon clears.
const priceFailTTL = time.Minute

// priceListTimeout bounds the model list request that looks up a price, so
// a slow host only delays the estimate, not the page.
const priceListTimeout = 5 * time.Second

// priceCache remembers the prices a host's model list reported, per
// provider, so a page that polls does not ask the host each time.
type priceCache struct {
	mu      sync.Mutex
	entries map[string]priceEntry
}

type priceEntry struct {
	at     time.Time
	ttl    time.Duration
	prices map[string]Price
}

// RoleQuote returns the window and price of the model picked for role. The
// price comes from the provider's preset, matched by type and base URL, or
// else from the host's model list where it reports prices, as OpenRouter
// does. A role with no model picked is store.ErrNotFound. A host that fails
// to list its models only leaves the price unknown.
func (s *Settings) RoleQuote(ctx context.Context, role string) (RoleQuote, error) {
	p, name, err := s.Usage.AIRoleProvider(ctx, role)
	if err != nil {
		return RoleQuote{}, err
	}
	q := RoleQuote{ContextTokens: p.ContextTokens}
	if price, ok := presetPrice(p, name); ok {
		q.Price = &price
		return q, nil
	}
	if p.Type == TypeOpenAICompatible {
		if price, ok := s.listedPrices(ctx, p)[name]; ok {
			q.Price = &price
		}
	}
	return q, nil
}

func presetPrice(p store.AIProvider, model string) (Price, bool) {
	ps, err := Presets()
	if err != nil {
		return Price{}, false
	}
	for _, pre := range ps {
		if pre.Type == p.Type && sameBaseURL(pre.BaseURL, p.BaseURL, p.Type) {
			price, ok := pre.Prices[model]
			return price, ok
		}
	}
	return Price{}, false
}

func sameBaseURL(a, b, typ string) bool {
	norm := func(u string) string {
		u = strings.TrimSuffix(strings.TrimSpace(u), "/")
		if u == "" && typ == TypeAnthropic {
			u = AnthropicBaseURL
		}
		return strings.ToLower(u)
	}
	return norm(a) == norm(b)
}

func (s *Settings) listedPrices(ctx context.Context, p store.AIProvider) map[string]Price {
	now := time.Now
	if s.Clock != nil {
		now = s.Clock
	}
	key := p.ID + "\x00" + p.BaseURL + "\x00" + strconv.FormatInt(p.UpdatedAt.UnixNano(), 10)
	s.prices.mu.Lock()
	e, ok := s.prices.entries[key]
	s.prices.mu.Unlock()
	if ok && now().Sub(e.at) < e.ttl {
		return e.prices
	}
	ctx, cancel := context.WithTimeout(ctx, priceListTimeout)
	defer cancel()
	prices := map[string]Price{}
	models, err := s.ListModels(ctx, p)
	ttl := priceTTL
	if err != nil {
		ttl = priceFailTTL
		if s.Logger != nil {
			s.Logger.WarnContext(ctx, "list model prices", "provider", p.ID, "err", err)
		}
	}
	for _, m := range models {
		if m.Price != nil {
			prices[m.Name] = *m.Price
		}
	}
	s.prices.mu.Lock()
	if s.prices.entries == nil {
		s.prices.entries = map[string]priceEntry{}
	}
	s.prices.entries[key] = priceEntry{at: now(), ttl: ttl, prices: prices}
	s.prices.mu.Unlock()
	return prices
}

// perMillion reads an OpenRouter price, a decimal string of dollars per
// token, as dollars per million tokens, rounded to a billionth of a dollar.
func perMillion(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return math.Round(v*1e15) / 1e9, true
}
