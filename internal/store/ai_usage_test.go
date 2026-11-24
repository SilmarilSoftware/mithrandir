package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAIUsage(t *testing.T) {
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, member := mustUser(t, s, "plex-m", RoleMember)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []AIProvider{
		{ID: "prov-b", Type: "anthropic", Name: "Claude", MonthlyTokenCap: 1000},
		{ID: "prov-a", Type: "ollama", Name: "Ollama", BaseURL: "http://ollama:11434"},
	} {
		if _, err := a.CreateAIProvider(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := a.AIProvider(ctx, "prov-b"); err != nil || got.MonthlyTokenCap != 1000 {
		t.Fatalf("AIProvider cap = %+v, %v", got, err)
	}

	monthStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	record := func(at time.Time, u AIUsage) {
		t.Helper()
		*now = at
		if err := s.RecordAIUsage(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	record(monthStart.Add(-time.Hour), AIUsage{ProviderID: "prov-b", Role: "chat", Model: "claude", InputTokens: 500, OutputTokens: 500, Latency: time.Second, OK: true})
	record(t0, AIUsage{ProviderID: "prov-b", Role: "categorize", Model: "claude", InputTokens: 300, OutputTokens: 100, Latency: 2 * time.Second, OK: true})
	record(t0.Add(time.Minute), AIUsage{ProviderID: "prov-b", Role: "chat", Model: "claude", Latency: 500 * time.Millisecond})
	record(t0.Add(2*time.Minute), AIUsage{ProviderID: "prov-a", Role: "embed", Model: "nomic", InputTokens: 7, Latency: 40 * time.Millisecond, OK: true})
	if err := s.RecordAIUsage(ctx, AIUsage{ProviderID: "missing", Role: "chat", Model: "m"}); err == nil {
		t.Error("RecordAIUsage for an unknown provider succeeded")
	}
	if err := s.RecordAIUsage(ctx, AIUsage{ProviderID: "prov-a", Role: "vision", Model: "m"}); err == nil {
		t.Error("RecordAIUsage with an unknown role succeeded")
	}

	if b, err := s.AITokenBudget(ctx, "prov-b", monthStart); err != nil || b != (AITokenBudget{Cap: 1000, Used: 400}) {
		t.Errorf("AITokenBudget(prov-b) = %+v, %v, want cap 1000 used 400 (last month's calls left out)", b, err)
	}
	if b, err := s.AITokenBudget(ctx, "prov-a", monthStart); err != nil || b != (AITokenBudget{Used: 7}) {
		t.Errorf("AITokenBudget(prov-a) = %+v, %v", b, err)
	}
	if _, err := s.AITokenBudget(ctx, "missing", monthStart); !errors.Is(err, ErrNotFound) {
		t.Errorf("AITokenBudget(missing) = %v, want ErrNotFound", err)
	}

	got, err := a.AIUsageByProvider(ctx, monthStart, monthStart.AddDate(0, 1, 0))
	if err != nil {
		t.Fatal(err)
	}
	want := []AIProviderUsage{
		{ProviderID: "prov-b", ProviderName: "Claude", MonthlyTokenCap: 1000, Calls: 2, FailedCalls: 1, InputTokens: 300, OutputTokens: 100, Latency: 2500 * time.Millisecond},
		{ProviderID: "prov-a", ProviderName: "Ollama", Calls: 1, InputTokens: 7, Latency: 40 * time.Millisecond},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("AIUsageByProvider = %+v\nwant %+v", got, want)
	}
	// The period's end is exclusive; providers with no calls still show.
	got, err = a.AIUsageByProvider(ctx, monthStart, t0.Add(2*time.Minute))
	if err != nil || len(got) != 2 || got[1].Calls != 0 || got[1].InputTokens != 0 {
		t.Errorf("AIUsageByProvider before the embed call = %+v, %v", got, err)
	}

	// Usage goes with its provider.
	if err := a.DeleteAIProvider(ctx, "prov-a"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ai_usage WHERE provider_id = 'prov-a'").Scan(&n); err != nil || n != 0 {
		t.Errorf("usage rows after deleting the provider = %d, %v", n, err)
	}

	// Members have no admin scope, so they cannot read usage.
	if _, err := member.Admin(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("member.Admin = %v, want ErrNotFound", err)
	}
}

func TestAIRoleProvider(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	if _, _, err := s.AIRoleProvider(ctx, "chat"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AIRoleProvider with nothing picked = %v, want ErrNotFound", err)
	}
	p := AIProvider{ID: "prov-1", Type: "ollama", Name: "Ollama", BaseURL: "http://ollama:11434", Tools: true, MonthlyTokenCap: 50}
	if _, err := s.BootstrapAIProvider(ctx, p, map[string]string{"chat": "qwen3:8b"}); err != nil {
		t.Fatal(err)
	}
	got, model, err := s.AIRoleProvider(ctx, "chat")
	if err != nil || model != "qwen3:8b" || got.ID != "prov-1" || !got.Tools || got.MonthlyTokenCap != 50 {
		t.Errorf("AIRoleProvider(chat) = %+v, %q, %v", got, model, err)
	}
	if _, _, err := s.AIRoleProvider(ctx, "embed"); !errors.Is(err, ErrNotFound) {
		t.Errorf("AIRoleProvider(embed) = %v, want ErrNotFound", err)
	}
}
