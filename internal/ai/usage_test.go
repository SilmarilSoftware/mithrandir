package ai

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
	"github.com/SilmarilSoftware/mithrandir/internal/metrics/metricstest"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type fakeUsage struct {
	// picked is the provider every role has picked, if set.
	picked  *store.AIProvider
	budget  store.AITokenBudget
	since   time.Time
	records []store.AIUsage
}

func (f *fakeUsage) RecordAIUsage(_ context.Context, u store.AIUsage) error {
	f.records = append(f.records, u)
	return nil
}

func (f *fakeUsage) AITokenBudget(_ context.Context, _ string, since time.Time) (store.AITokenBudget, error) {
	f.since = since
	return f.budget, nil
}

func (f *fakeUsage) AIRoleProvider(context.Context, string) (store.AIProvider, string, error) {
	if f.picked != nil {
		return *f.picked, "m", nil
	}
	return store.AIProvider{}, "", store.ErrNotFound
}

// slowModel advances the clock by took on every call.
type slowModel struct {
	now      *time.Time
	took     time.Duration
	usage    Usage
	messages []Message
	err      error
	calls    int
}

func (m *slowModel) Capabilities() Capabilities { return Capabilities{Tools: true} }

func (m *slowModel) Chat(context.Context, Request) (*Response, error) {
	m.calls++
	*m.now = m.now.Add(m.took)
	if m.err != nil {
		return nil, m.err
	}
	return &Response{Text: "ok", Messages: m.messages, Usage: m.usage}, nil
}

func (m *slowModel) Embed(context.Context, []string) ([][]float32, error) {
	m.calls++
	*m.now = m.now.Add(m.took)
	return [][]float32{{1}}, m.err
}

func TestMeteredModel(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 24, 3, 0, 0, 0, time.FixedZone("EST", -5*3600))
	p := store.AIProvider{ID: "prov-1", Name: "Claude"}
	tests := []struct {
		name      string
		budget    store.AITokenBudget
		inner     *slowModel
		wantErr   error
		wantCalls int
		want      []store.AIUsage
	}{
		{
			name:  "records a call",
			inner: &slowModel{took: 1500 * time.Millisecond, usage: Usage{InputTokens: 120, OutputTokens: 30}}, wantCalls: 1,
			want: []store.AIUsage{{ProviderID: "prov-1", Role: "chat", Model: "claude-x", InputTokens: 120, OutputTokens: 30, Latency: 1500 * time.Millisecond, OK: true}},
		},
		{
			name:  "records cached tokens",
			inner: &slowModel{took: time.Second, usage: Usage{InputTokens: 5600, OutputTokens: 13, CacheReadTokens: 5500, CacheWriteTokens: 40}}, wantCalls: 1,
			want: []store.AIUsage{{ProviderID: "prov-1", Role: "chat", Model: "claude-x", InputTokens: 5600, OutputTokens: 13,
				CacheReadTokens: 5500, CacheWriteTokens: 40, Latency: time.Second, OK: true}},
		},
		{
			name:   "records a failed call",
			budget: store.AITokenBudget{Cap: 1000, Used: 999},
			inner:  &slowModel{took: time.Second, err: ErrHost}, wantErr: ErrHost, wantCalls: 1,
			want: []store.AIUsage{{ProviderID: "prov-1", Role: "chat", Model: "claude-x", Latency: time.Second, Failure: "other"}},
		},
		{
			name:  "records the tokens a failed call spent",
			inner: &slowModel{took: time.Second, err: &usageError{err: ErrInvalidOutput, usage: Usage{InputTokens: 50, OutputTokens: 5}}}, wantErr: ErrInvalidOutput, wantCalls: 1,
			want: []store.AIUsage{{ProviderID: "prov-1", Role: "chat", Model: "claude-x", InputTokens: 50, OutputTokens: 5, Latency: time.Second, Failure: "unsupported"}},
		},
		{
			name:  "records a timeout apart",
			inner: &slowModel{took: time.Second, err: fmt.Errorf("chat: %w", context.DeadlineExceeded)}, wantErr: context.DeadlineExceeded, wantCalls: 1,
			want: []store.AIUsage{{ProviderID: "prov-1", Role: "chat", Model: "claude-x", Latency: time.Second, Failure: "timeout"}},
		},
		{
			name:  "records a cancelled call apart",
			inner: &slowModel{took: time.Second, err: context.Canceled}, wantErr: context.Canceled, wantCalls: 1,
			want: []store.AIUsage{{ProviderID: "prov-1", Role: "chat", Model: "claude-x", Latency: time.Second, Failure: "cancelled"}},
		},
		{
			name: "records the tools a reply asked to call",
			inner: &slowModel{took: time.Second, usage: Usage{InputTokens: 10}, messages: []Message{
				{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "1", Name: "search"}, {ID: "2", Name: "search"}}},
				{Role: RoleTool, ToolResults: []ToolResult{{ID: "1"}, {ID: "2"}}},
				{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "3", Name: "details"}}},
			}},
			wantCalls: 1,
			want:      []store.AIUsage{{ProviderID: "prov-1", Role: "chat", Model: "claude-x", InputTokens: 10, Latency: time.Second, OK: true, ToolCalls: 3}},
		},
		{
			name:   "refuses once the cap is used",
			budget: store.AITokenBudget{Cap: 1000, Used: 1000},
			inner:  &slowModel{}, wantErr: ErrTokenCap,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clock := now
			tc.inner.now = &clock
			u := &fakeUsage{budget: tc.budget}
			s := &Settings{Usage: u, Clock: func() time.Time { return clock }}
			m := s.Metered(tc.inner, p, ModelRoleChat, "claude-x")
			if m.Capabilities() != tc.inner.Capabilities() {
				t.Error("Metered changed the model's capabilities")
			}
			_, err := m.Chat(ctx, Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Chat error = %v, want %v", err, tc.wantErr)
			}
			if tc.inner.calls != tc.wantCalls {
				t.Errorf("inner calls = %d, want %d", tc.inner.calls, tc.wantCalls)
			}
			if len(u.records) != len(tc.want) || (len(tc.want) > 0 && u.records[0] != tc.want[0]) {
				t.Errorf("records = %+v, want %+v", u.records, tc.want)
			}
			// The cap counts the calendar month in UTC: 03:00 EST on the 24th is
			// 08:00 UTC, still November.
			if want := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC); !u.since.Equal(want) {
				t.Errorf("budget since = %v, want %v", u.since, want)
			}
		})
	}
}

func TestMeteredEmbedder(t *testing.T) {
	clock := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	inner := &slowModel{now: &clock, took: 40 * time.Millisecond}
	u := &fakeUsage{}
	s := &Settings{Usage: u, Clock: func() time.Time { return clock }}
	e := s.MeteredEmbedder(inner, store.AIProvider{ID: "prov-1"}, "nomic")
	if _, err := e.Embed(context.Background(), []string{"a"}); err != nil {
		t.Fatal(err)
	}
	want := store.AIUsage{ProviderID: "prov-1", Role: "embed", Model: "nomic", Latency: 40 * time.Millisecond, OK: true}
	if len(u.records) != 1 || u.records[0] != want {
		t.Errorf("records = %+v, want %+v", u.records, want)
	}
	u.budget = store.AITokenBudget{Cap: 5, Used: 9}
	if _, err := e.Embed(context.Background(), []string{"a"}); !errors.Is(err, ErrTokenCap) || inner.calls != 1 {
		t.Errorf("Embed over the cap = %v after %d calls, want ErrTokenCap and no new call", err, inner.calls)
	}
}

func TestRoleModelWithNothingPicked(t *testing.T) {
	s := &Settings{Usage: &fakeUsage{}}
	if _, err := s.RoleModel(context.Background(), ModelRoleChat); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("RoleModel = %v, want store.ErrNotFound", err)
	}
	if _, err := s.RoleEmbedder(context.Background()); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("RoleEmbedder = %v, want store.ErrNotFound", err)
	}
}

func TestRoleModelSendsParallelCallsOnlyToACloudPreset(t *testing.T) {
	for _, tc := range []struct {
		p    store.AIProvider
		want int
	}{
		{store.AIProvider{ID: "p", Type: TypeOpenAICompatible, BaseURL: "https://api.openai.com/v1"}, 4},
		{store.AIProvider{ID: "p", Type: TypeOllama, BaseURL: "http://localhost:11434"}, 1},
		{store.AIProvider{ID: "p", Type: TypeOpenAICompatible, BaseURL: "http://10.0.0.5:8080/v1"}, 1},
	} {
		s := &Settings{Usage: &fakeUsage{picked: &tc.p}}
		m, err := s.RoleModel(context.Background(), ModelRoleCategorize)
		if err != nil {
			t.Fatal(err)
		}
		if got := m.Capabilities().ParallelCalls; got != tc.want {
			t.Errorf("%s %s: ParallelCalls = %d, want %d", tc.p.Type, tc.p.BaseURL, got, tc.want)
		}
	}
}

func TestMeteredCallsMoveTheAICounters(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	m := metrics.New("dev", metrics.Gauges{}, nil)
	s := &Settings{Usage: &fakeUsage{}, Clock: func() time.Time { return clock }, Observe: m.ObserveAI}
	p := store.AIProvider{ID: "prov-1", Name: "Home Claude", Type: TypeAnthropic}
	ok := s.Metered(&slowModel{now: &clock, usage: Usage{InputTokens: 120, OutputTokens: 30, CacheReadTokens: 100, CacheWriteTokens: 15}}, p, ModelRoleChat, "claude-x")
	bad := s.Metered(&slowModel{now: &clock, err: ErrHost}, p, ModelRoleChat, "claude-x")
	if _, err := ok.Chat(ctx, Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Chat(ctx, Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); !errors.Is(err, ErrHost) {
		t.Fatalf("Chat error = %v, want ErrHost", err)
	}

	fams := metricstest.Scrape(t, m.Handler())
	tests := []struct {
		name   string
		labels map[string]string
		want   float64
	}{
		{"mithrandir_ai_requests_total", map[string]string{"role": "chat", "provider_kind": TypeAnthropic, "outcome": "ok"}, 1},
		{"mithrandir_ai_requests_total", map[string]string{"role": "chat", "provider_kind": TypeAnthropic, "outcome": "error"}, 1},
		{"mithrandir_ai_tokens_total", map[string]string{"role": "chat", "provider_kind": TypeAnthropic, "direction": "input"}, 120},
		{"mithrandir_ai_tokens_total", map[string]string{"role": "chat", "provider_kind": TypeAnthropic, "direction": "output"}, 30},
		{"mithrandir_ai_tokens_total", map[string]string{"role": "chat", "provider_kind": TypeAnthropic, "direction": "cache_read"}, 100},
		{"mithrandir_ai_tokens_total", map[string]string{"role": "chat", "provider_kind": TypeAnthropic, "direction": "cache_write"}, 15},
	}
	for _, tt := range tests {
		if got := metricstest.Value(fams, tt.name, tt.labels); got != tt.want {
			t.Errorf("%s%v = %v, want %v", tt.name, tt.labels, got, tt.want)
		}
	}
	for _, label := range []string{"provider_kind", "role"} {
		for _, v := range metricstest.LabelValues(fams, "mithrandir_ai_requests_total", label) {
			if v == p.Name || v == p.ID {
				t.Errorf("label %s = %q; want the provider type, never its name or ID", label, v)
			}
		}
	}
}

func TestModelSpansCarryNoPromptReplyOrKey(t *testing.T) {
	ctx := context.Background()
	clock := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	rec := tracetest.NewSpanRecorder()
	s := &Settings{Usage: &fakeUsage{}, Clock: func() time.Time { return clock },
		Tracer: sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)).Tracer("test")}
	const key, prompt, reply = "sk-ant-s3cret", "my secret prompt", "ok"
	p := store.AIProvider{ID: "prov-1", Name: "Home Claude", Type: TypeAnthropic, APIKeySealed: []byte(key)}
	m := s.Metered(&slowModel{now: &clock, usage: Usage{InputTokens: 120, OutputTokens: 30, CacheReadTokens: 90, CacheWriteTokens: 10}}, p, ModelRoleChat, "claude-x")
	if _, err := m.Chat(ctx, Request{System: prompt, Messages: []Message{{Role: RoleUser, Text: prompt}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MeteredEmbedder(&slowModel{now: &clock}, p, "embed-x").Embed(ctx, []string{prompt}); err != nil {
		t.Fatal(err)
	}

	spans := rec.Ended()
	if len(spans) != 2 || spans[0].Name() != "ai chat" || spans[1].Name() != "ai embed" {
		t.Fatalf("spans = %v, want ai chat and ai embed", spans)
	}
	got := map[string]string{}
	for _, kv := range spans[0].Attributes() {
		got[string(kv.Key)] = kv.Value.String()
	}
	want := map[string]string{"mithrandir.ai.role": "chat", "gen_ai.provider.name": TypeAnthropic, "gen_ai.request.model": "claude-x",
		"gen_ai.usage.input_tokens": "120", "gen_ai.usage.output_tokens": "30",
		"gen_ai.usage.cache_read.input_tokens": "90", "gen_ai.usage.cache_creation.input_tokens": "10"}
	if !maps.Equal(got, want) {
		t.Errorf("chat span attributes = %v, want %v", got, want)
	}
	for _, sp := range spans {
		for _, kv := range sp.Attributes() {
			if v := kv.Value.String(); strings.Contains(v, key) || strings.Contains(v, prompt) || v == reply || v == p.Name || v == p.ID {
				t.Errorf("span %s attribute %s = %q", sp.Name(), kv.Key, v)
			}
		}
		if len(sp.Events()) != 0 {
			t.Errorf("span %s has events %v; want none", sp.Name(), sp.Events())
		}
	}
}
