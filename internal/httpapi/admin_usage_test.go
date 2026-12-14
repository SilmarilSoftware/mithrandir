package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestUsageRangeEndsAtTheViewersNextMidnight(t *testing.T) {
	t.Parallel()
	day := 24 * time.Hour
	for _, c := range []struct {
		name         string
		days, offset int
		until        time.Time
		bucket       time.Duration
		buckets      int
	}{
		{"UTC, by day", 7, 0, time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), day, 7},
		// 02:00 on the 23rd in Los Angeles: its day ends at 08:00 UTC on the 24th.
		{"behind UTC", 30, -480, time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC), day, 30},
		// 20:00 on the 23rd in Sydney: its day ends at 14:00 UTC on the 23rd.
		{"ahead of UTC", 7, 600, time.Date(2026, 11, 23, 14, 0, 0, 0, time.UTC), day, 7},
		{"a quarter, by week", 90, 0, time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), 7 * day, 13},
		{"a year, by week", 365, 0, time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), 7 * day, 53},
	} {
		r := usageRange(t0, c.days, c.offset)
		if !r.Until.Equal(c.until) || r.Bucket != c.bucket || r.Buckets != c.buckets {
			t.Errorf("%s: range = %+v, want until %v in %d buckets of %v", c.name, r, c.until, c.buckets, c.bucket)
		}
		if !r.Since().Before(t0) || r.Until.Sub(t0) > day {
			t.Errorf("%s: range %v to %v does not end on the day of %v", c.name, r.Since(), r.Until, t0)
		}
	}
}

func TestUsageReportForAdmins(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	member := e.signIn(t, "plex-member", store.RoleMember)
	id := e.createProvider(t, admin, `{"type":"ollama","name":"Ollama","baseUrl":"http://ollama.invalid:11434"}`)
	ctx := context.Background()
	if err := e.st.RecordAIUsage(ctx, store.AIUsage{ProviderID: id, Role: "chat", Model: "qwen3:1.7b", InputTokens: 400, OutputTokens: 100, Latency: time.Second, OK: true}); err != nil {
		t.Fatal(err)
	}
	if err := e.st.CountPlexWrites(ctx, 2, 1); err != nil {
		t.Fatal(err)
	}

	code, out := e.send(t, admin, "GET", "/api/v1/admin/usage?days=7", "")
	if code != http.StatusOK {
		t.Fatalf("usage = %d %v", code, out)
	}
	if out["since"] != "2026-11-17T00:00:00Z" || out["until"] != "2026-11-24T00:00:00Z" || out["bucketDays"] != 1.0 {
		t.Errorf("period = %v to %v by %v days, want the week to the end of today", out["since"], out["until"], out["bucketDays"])
	}
	if b := out["buckets"].([]any); len(b) != 7 || b[0] != "2026-11-17T00:00:00Z" || b[6] != "2026-11-23T00:00:00Z" {
		t.Errorf("buckets = %v, want each day of the week", b)
	}
	totals := out["totals"].(map[string]any)
	if totals["users"] != 2.0 || totals["owners"] != 0.0 || totals["servers"] != 0.0 {
		t.Errorf("totals = %v, want two users and no servers", totals)
	}
	if users := out["users"].([]any); len(users) != 2 || users[0].(map[string]any)["role"] != "admin" {
		t.Errorf("users = %v, want both, the admin first", users)
	}
	models := out["models"].([]any)
	if len(models) != 1 {
		t.Fatalf("models = %v, want the one called", models)
	}
	m := models[0].(map[string]any)
	tokens := m["tokens"].([]any)
	if m["provider"] != "Ollama" || m["model"] != "qwen3:1.7b" || m["calls"] != 1.0 || len(tokens) != 7 || tokens[6] != 500.0 {
		t.Errorf("model = %v, want 500 tokens today", m)
	}
	if chats := out["chats"].(map[string]any); len(chats["messages"].([]any)) != 7 {
		t.Errorf("chats = %v, want a count per day", chats)
	}
	// Signing in made both people active today; the member owns no server.
	act := out["activity"].(map[string]any)
	if owners, shared := act["owners"].([]any), act["shared"].([]any); len(owners) != 7 || shared[6] != 2.0 || act["people"] != 2.0 || act["lastWeek"] != 2.0 {
		t.Errorf("activity = %v, want both people active today", act)
	}
	if p, r := out["proposals"].([]any), out["replies"].(map[string]any); len(p) != 0 || r["count"] != 0.0 || m["timedOut"] != 0.0 {
		t.Errorf("proposals %v, replies %v, timeouts %v, want none", p, r, m["timedOut"])
	}
	plex := out["plex"].(map[string]any)
	if added, removed := plex["added"].([]any), plex["removed"].([]any); len(plex["webhooks"].([]any)) != 7 ||
		added[6] != 2.0 || removed[6] != 1.0 || len(plex["syncs"].([]any)) != 0 || plex["changedCollections"] != 0.0 {
		t.Errorf("plex = %v, want two films added and one removed today, no syncs", plex)
	}
	hk := out["housekeeping"].(map[string]any)
	if db := hk["database"].(map[string]any); db["fileBytes"].(float64) <= 0 || hk["compactedAt"] != nil || hk["uncategorized"] != 0.0 {
		t.Errorf("housekeeping = %v, want the database's size and no compaction", hk)
	}

	if code, out := e.send(t, admin, "GET", "/api/v1/admin/usage?days=365&utcOffset=-480", ""); code != http.StatusOK ||
		out["bucketDays"] != 7.0 || len(out["buckets"].([]any)) != 53 || out["until"] != "2026-11-24T08:00:00Z" {
		t.Errorf("a year = %d since %v until %v by %v days", code, out["since"], out["until"], out["bucketDays"])
	}
	for _, q := range []string{"?days=12", "?utcOffset=900", "?days=week"} {
		if code, out := e.send(t, admin, "GET", "/api/v1/admin/usage"+q, ""); code != http.StatusUnprocessableEntity {
			t.Errorf("usage %s = %d %v, want 422", q, code, out)
		}
	}
	if code, out := e.send(t, member, "GET", "/api/v1/admin/usage", ""); code != http.StatusNotFound {
		t.Errorf("member usage = %d %v, want 404", code, out)
	}
}

func TestUsageSettingsKeepHistoryForAYearUntilAnAdminPicks(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	member := e.signIn(t, "plex-member", store.RoleMember)
	const path = "/api/v1/admin/usage-settings"

	if code, out := e.send(t, admin, "GET", path, ""); code != http.StatusOK || out["retentionDays"] != 365.0 {
		t.Errorf("GET = %d %v, want a year", code, out)
	}
	for _, days := range []string{"90", "0"} {
		if code, out := e.send(t, admin, "PUT", path, `{"retentionDays":`+days+`}`); code != http.StatusOK {
			t.Errorf("PUT %s days = %d %v", days, code, out)
		}
	}
	if code, out := e.send(t, admin, "GET", path, ""); code != http.StatusOK || out["retentionDays"] != 0.0 {
		t.Errorf("GET after keeping everything = %d %v", code, out)
	}
	for _, days := range []string{"30", "400", "-1"} {
		if code, out := e.send(t, admin, "PUT", path, `{"retentionDays":`+days+`}`); code != http.StatusUnprocessableEntity {
			t.Errorf("PUT %s days = %d %v, want 422", days, code, out)
		}
	}
	for _, method := range []string{"GET", "PUT"} {
		if code, out := e.send(t, member, method, path, `{"retentionDays":90}`); code != http.StatusNotFound {
			t.Errorf("member %s = %d %v, want 404", method, code, out)
		}
	}
}
