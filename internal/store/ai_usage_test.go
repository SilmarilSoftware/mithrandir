package store

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"testing"
	"time"
)

func TestAIUsage(t *testing.T) {
	t.Parallel()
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
	record(t0, AIUsage{ProviderID: "prov-b", Role: "categorize", Model: "claude", InputTokens: 300, OutputTokens: 100,
		CacheReadTokens: 200, CacheWriteTokens: 50, Latency: 2 * time.Second, OK: true})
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
		{ProviderID: "prov-b", ProviderName: "Claude", MonthlyTokenCap: 1000, Calls: 2, FailedCalls: 1, InputTokens: 300, OutputTokens: 100,
			CacheReadTokens: 200, CacheWriteTokens: 50, Latency: 2500 * time.Millisecond},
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
	t.Parallel()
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

func TestLastJobRunAIUsage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov", Type: "anthropic", Name: "Claude"}); err != nil {
		t.Fatal(err)
	}
	const typ = "proposals.categorize"
	last := func(tn *Tenant, payload string) (JobRunAIUsage, error) {
		return tn.LastJobRunAIUsage(ctx, typ, []byte(payload), "categorize")
	}
	if _, err := last(tn, "lib-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no finished run: err = %v, want ErrNotFound", err)
	}
	record := func(runID string, at time.Time, role string, in, out int) {
		t.Helper()
		*now = at
		// A tenth of the input is read from the cache.
		u := AIUsage{ProviderID: "prov", Role: role, Model: "claude", InputTokens: in, OutputTokens: out, CacheReadTokens: in / 10, OK: true}
		if err := s.RecordAIUsage(WithJobRun(ctx, runID), u); err != nil {
			t.Fatal(err)
		}
	}
	run := func(start time.Time, calls func(runID string)) string {
		t.Helper()
		q, err := tn.EnqueueJob(ctx, typ, []byte("lib-1"))
		if err != nil {
			t.Fatal(err)
		}
		*now = start
		if _, ok, err := s.ReceiveJob(ctx); err != nil || !ok {
			t.Fatalf("ReceiveJob = %v, %v", ok, err)
		}
		calls(q.ID)
		*now = now.Add(time.Minute)
		if err := s.FinishJob(ctx, q.ID, ""); err != nil {
			t.Fatal(err)
		}
		return q.ID
	}

	record("", t0, "categorize", 1000, 1000) // before the run, in no job
	first := run(t0.Add(time.Minute), func(id string) {
		record(id, t0.Add(2*time.Minute), "categorize", 300, 100)
		record(id, t0.Add(3*time.Minute), "chat", 50, 50)           // another role
		record("", t0.Add(3*time.Minute), "categorize", 1000, 1000) // meanwhile, in no job
		record(id, t0.Add(4*time.Minute), "categorize", 200, 60)
	})
	record("", t0.Add(time.Hour), "categorize", 1000, 1000) // after it
	got, err := last(tn, "lib-1")
	want := JobRunAIUsage{JobID: first, Status: JobSucceeded, FinishedAt: t0.Add(5 * time.Minute), Calls: 2, InputTokens: 500, OutputTokens: 160, CacheReadTokens: 50}
	if err != nil || got != want {
		t.Errorf("LastJobRunAIUsage = %+v, %v, want %+v", got, err, want)
	}

	// A later run with no calls is the latest.
	second := run(t0.Add(2*time.Hour), func(string) {})
	if got, err := last(tn, "lib-1"); err != nil || got.JobID != second || got.Calls != 0 || got.InputTokens != 0 {
		t.Errorf("after a second run = %+v, %v", got, err)
	}
	// Another library or another user has none.
	if _, err := last(tn, "lib-2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another library: err = %v, want ErrNotFound", err)
	}
	if _, err := last(other, "lib-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user: err = %v, want ErrNotFound", err)
	}
}

// A categorize run and a new-media job run side by side and call the same
// model. Each is charged its own calls, and only those of its last attempt.
func TestJobRunAIUsageCountsOnlyItsOwnCalls(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov", Type: "anthropic", Name: "Claude"}); err != nil {
		t.Fatal(err)
	}
	const categorize, newMedia = "proposals.categorize", "outputs.new_media"
	enqueue := func(typ string) string {
		t.Helper()
		run, err := tn.EnqueueJob(ctx, typ, []byte("lib-1"))
		if err != nil {
			t.Fatal(err)
		}
		return run.ID
	}
	start := func(at time.Time, id, typ string) {
		t.Helper()
		*now = at
		if run, ok, err := s.ReceiveJobFrom(ctx, JobQueue(typ)); err != nil || !ok || run.ID != id {
			t.Fatalf("ReceiveJobFrom(%s) = %+v, %v, %v; want %s", JobQueue(typ), run, ok, err, id)
		}
	}
	call := func(at time.Time, runID string, in, out int) {
		t.Helper()
		*now = at
		u := AIUsage{ProviderID: "prov", Role: "categorize", Model: "claude", InputTokens: in, OutputTokens: out, OK: true}
		if err := s.RecordAIUsage(WithJobRun(ctx, runID), u); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(at time.Time, id string) {
		t.Helper()
		*now = at
		if err := s.FinishJob(ctx, id, ""); err != nil {
			t.Fatal(err)
		}
	}
	minute := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }

	cat, media := enqueue(categorize), enqueue(newMedia)
	start(minute(0), cat, categorize)
	call(minute(1), cat, 100, 10) // the attempt that fails
	if err := s.RetryJob(ctx, cat, "boom", 0); err != nil {
		t.Fatal(err)
	}
	start(minute(2), media, newMedia)
	call(minute(3), media, 1000, 1000)
	start(minute(4), cat, categorize)
	call(minute(5), cat, 300, 100)
	call(minute(6), media, 1000, 1000)
	finish(minute(7), cat)
	finish(minute(8), media)

	for _, tc := range []struct {
		typ, id          string
		calls, in, out   int64
		finishedAtMinute int
	}{
		{categorize, cat, 1, 300, 100, 7},
		{newMedia, media, 2, 2000, 2000, 8},
	} {
		got, err := tn.LastJobRunAIUsage(ctx, tc.typ, []byte("lib-1"), "categorize")
		want := JobRunAIUsage{JobID: tc.id, Status: JobSucceeded, FinishedAt: minute(tc.finishedAtMinute), Calls: tc.calls, InputTokens: tc.in, OutputTokens: tc.out}
		if err != nil || got != want {
			t.Errorf("%s: LastJobRunAIUsage = %+v, %v, want %+v", tc.typ, got, err, want)
		}
	}
}

// Before runs were recorded, jobs ran one at a time, so a call belongs to
// the run whose last attempt was under way when it was made.
func TestMigrationGivesEarlierCallsTheirRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "mithrandir.db"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 44); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO ai_providers (id, type, name, created_at, updated_at) VALUES ('prov', 'ollama', 'Ollama', 1, 1)`,
		`INSERT INTO job_runs (id, type, queue, status, message_id, payload, created_at, updated_at, started_at) VALUES
			('run-a', 'proposals.categorize', 'proposals', 'running', 'm_a', x'', 1, 1, 10),
			('run-b', 'index.build', 'index', 'running', 'm_b', x'', 2, 2, 30),
			('run-c', 'chat.turn', 'chat', 'running', 'm_c', x'', 3, 3, 50)`,
		`UPDATE job_runs SET status = 'succeeded', finished_at = started_at + 10 WHERE id IN ('run-a', 'run-b')`,
		`INSERT INTO ai_usage (id, provider_id, role, model, input_tokens, output_tokens, latency_ms, ok, created_at) VALUES
			(1, 'prov', 'categorize', 'm', 1, 1, 1, 1, 5), (2, 'prov', 'categorize', 'm', 1, 1, 1, 1, 10),
			(3, 'prov', 'categorize', 'm', 1, 1, 1, 1, 20), (4, 'prov', 'test', 'm', 1, 1, 1, 1, 25),
			(5, 'prov', 'embed', 'm', 1, 1, 1, 1, 35), (6, 'prov', 'chat', 'm', 1, 1, 1, 1, 55)`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(job_run_id, '') FROM ai_usage ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	got := map[int]string{}
	for rows.Next() {
		var id int
		var run string
		if err := rows.Scan(&id, &run); err != nil {
			t.Fatal(err)
		}
		got[id] = run
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// Call 6 was made under a run that never finished; its next attempt starts
	// the count again, so it is left with no run.
	want := map[int]string{1: "", 2: "run-a", 3: "run-a", 4: "", 5: "run-b", 6: ""}
	if !maps.Equal(got, want) {
		t.Errorf("runs of the earlier calls = %v, want %v", got, want)
	}
}
