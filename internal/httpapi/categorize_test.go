package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestCategorizeRoutes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/libraries/" + r.libraryID + "/categorize"

	// No model is picked for categorization yet.
	status, body := e.review(t, r.s, "GET", path, nil)
	if status != http.StatusOK || body["available"] != false || !strings.Contains(body["unavailable"].(string), "model settings") ||
		body["job"] != nil || body["judged"] != float64(0) {
		t.Errorf("GET with no model = %d %v", status, body)
	}
	if status, body := e.review(t, r.s, "POST", path, nil); status != http.StatusConflict || !strings.Contains(body["detail"].(string), "model settings") {
		t.Errorf("POST with no model = %d %v, want 409", status, body)
	}

	if _, err := e.st.BootstrapAIProvider(ctx, store.AIProvider{ID: "prov-1", Type: ai.TypeOllama, Name: "Local", BaseURL: "http://ollama.invalid"},
		map[string]string{ai.ModelRoleCategorize: "small"}); err != nil {
		t.Fatal(err)
	}
	status, body = e.review(t, r.s, "GET", path, nil)
	if status != http.StatusOK || body["available"] != true || body["unavailable"] != nil {
		t.Errorf("GET with a model = %d %v", status, body)
	}
	// The first status has no summary yet: it says so and asks for a
	// recount, which the background queues.
	if body["stale"] != true {
		t.Errorf("GET before any summary = %v, want stale", body)
	}
	if err := e.categorize.QueueAskedRecounts(ctx); err != nil {
		t.Fatal(err)
	}
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(categorize.SummaryJobType, e.categorize.Summarize)
	if n, err := runner.Drain(ctx); err != nil || n != 1 {
		t.Fatalf("drain the recount = %d, %v, want one job", n, err)
	}
	_, body = e.review(t, r.s, "GET", path, nil)
	if body["stale"] != false {
		t.Errorf("GET after the recount = %v, want a fresh summary", body)
	}
	if _, ok := body["remaining"].(float64); !ok || body["judgedBefore"] != float64(0) {
		t.Errorf("GET with a model = %v, want remaining and judgedBefore counts", body)
	}
	if body["estimate"] != nil || body["lastRun"] != nil {
		t.Errorf("GET with no quote and no run = %v, want no estimate or last run", body)
	}

	// With the model's price known, the next run is estimated in tokens and
	// dollars; a local model's estimate has no cost.
	price := &ai.Price{Input: 2, Output: 10}
	e.categorize.Quote = func(context.Context) (ai.RoleQuote, error) { return ai.RoleQuote{Price: price}, nil }
	_, body = e.review(t, r.s, "GET", path, nil)
	est, _ := body["estimate"].(map[string]any)
	if est == nil || est["groups"] != body["remaining"] || est["tokensLow"].(float64) <= 0 ||
		est["tokensHigh"].(float64) <= est["tokensLow"].(float64) || est["costHigh"].(float64) <= est["costLow"].(float64) {
		t.Errorf("estimate = %v, want one call per remaining group with a cost range", body)
	}
	price = nil
	_, body = e.review(t, r.s, "GET", path, nil)
	if est, _ := body["estimate"].(map[string]any); est == nil || est["costLow"] != nil || est["costHigh"] != nil {
		t.Errorf("estimate without a price = %v, want tokens only", body["estimate"])
	}
	status, body = e.review(t, r.s, "POST", path, nil)
	job, _ := body["job"].(map[string]any)
	if status != http.StatusAccepted || body["started"] != true || job["type"] != categorize.JobType || job["status"] != "queued" {
		t.Fatalf("POST = %d %v, want 202 with a queued job", status, body)
	}
	if _, again := e.review(t, r.s, "POST", path, nil); again["started"] != false || again["job"].(map[string]any)["id"] != job["id"] {
		t.Errorf("POST while queued = %v, want the same job, not started", again)
	}
	if _, got := e.review(t, r.s, "GET", path, nil); got["job"] == nil || got["job"].(map[string]any)["id"] != job["id"] {
		t.Errorf("GET while queued = %v, want the queued job", got)
	}

	// Another user's library is 404.
	other := e.signInWithPlex(t, "plex-b")
	for _, m := range []string{"GET", "POST"} {
		if status, _ := e.review(t, other, m, path, nil); status != http.StatusNotFound {
			t.Errorf("another user %s = %d, want 404", m, status)
		}
	}

	// A friend the server is shared with cannot categorize: it proposes
	// collections, which only the owner manages.
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	fpath := "/api/v1/libraries/" + friend.libraryID + "/categorize"
	if status, body := e.review(t, friend.s, "GET", fpath, nil); status != http.StatusOK || body["available"] != false ||
		!strings.Contains(body["unavailable"].(string), "only the server owner") {
		t.Errorf("shared user GET = %d %v", status, body)
	}
	if status, body := e.review(t, friend.s, "POST", fpath, nil); status != http.StatusConflict || strings.HasPrefix(body["detail"].(string), "server_owner_required") {
		t.Errorf("shared user POST = %d %v, want 409 with a readable reason", status, body)
	}
}

// Auto-categorize on one library queues a run of that library only, and
// Home shows it on that library's card only (#396).
func TestCategorizeOneLibraryLeavesTheOthers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	s, tn, libs := e.syncedUser(t, "plex-a", fakeAccountToken, store.RoleMember)
	if len(libs) != 2 {
		t.Fatalf("Libraries = %v, want two", libs)
	}
	ids := map[string]string{}
	for _, l := range libs {
		ids[l.Title] = l.ID
	}
	if _, err := e.st.BootstrapAIProvider(ctx, store.AIProvider{ID: "prov-1", Type: ai.TypeOllama, Name: "Local", BaseURL: "http://ollama.invalid"},
		map[string]string{ai.ModelRoleCategorize: "small"}); err != nil {
		t.Fatal(err)
	}

	status, body := e.review(t, s, "POST", "/api/v1/libraries/"+ids["Movies"]+"/categorize", nil)
	if status != http.StatusAccepted || body["started"] != true {
		t.Fatalf("POST Movies categorize = %d %v, want 202 started", status, body)
	}
	h, err := tn.Home(ctx, categorize.JobType)
	if err != nil {
		t.Fatal(err)
	}
	var queued []string
	for _, j := range h.ActiveJobs {
		if j.Type == categorize.JobType {
			queued = append(queued, string(j.Payload))
		}
	}
	if len(queued) != 1 || queued[0] != ids["Movies"] {
		t.Errorf("categorize jobs queued for %v, want Movies (%s) only", queued, ids["Movies"])
	}

	resp, home := e.do(t, req{method: "GET", path: "/api/v1/home", token: s.Token})
	got := homeLibraries(t, home)
	movieJobs, _ := got["Movies"]["jobs"].([]any)
	shortJobs, _ := got["Shorts"]["jobs"].([]any)
	if resp.StatusCode != http.StatusOK || len(movieJobs) != 1 || len(shortJobs) != 0 {
		t.Errorf("Home jobs = Movies %v, Shorts %v, want one on Movies and none on Shorts", movieJobs, shortJobs)
	}
}

// A run a sync queued says so on Home, and one a person starts afterwards
// does not (#396).
func TestHomeSaysWhichRunsASyncStarted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	if _, err := e.st.BootstrapAIProvider(ctx, store.AIProvider{ID: "prov-1", Type: ai.TypeOllama, Name: "Local", BaseURL: "http://ollama.invalid"},
		map[string]string{ai.ModelRoleCategorize: "small"}); err != nil {
		t.Fatal(err)
	}
	// With categorizing after each sync turned on, the sync queues a run of
	// each library.
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	if status, body := e.review(t, admin, "PUT", "/api/v1/admin/categorize-settings", map[string]any{"afterSync": true}); status != http.StatusOK {
		t.Fatalf("turn on categorizing after sync = %d %v", status, body)
	}
	s, _, libs := e.syncedUser(t, "plex-a", fakeAccountToken, store.RoleMember)
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Events: e.events})
	runner.Register(categorize.JobType, func(context.Context, *jobs.Job) error { return nil })
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	triggers := func() map[string]any {
		_, body := e.do(t, req{method: "GET", path: "/api/v1/home", token: s.Token})
		out := map[string]any{}
		for title, l := range homeLibraries(t, body) {
			last, _ := l["lastCategorize"].(map[string]any)
			out[title] = last["trigger"]
		}
		return out
	}
	if got := triggers(); len(libs) != 2 || got["Movies"] != "schedule" || got["Shorts"] != "schedule" {
		t.Fatalf("after a sync, Home triggers = %v, want schedule on both libraries", got)
	}

	var movies string
	for _, l := range libs {
		if l.Title == "Movies" {
			movies = l.ID
		}
	}
	if status, body := e.review(t, s, "POST", "/api/v1/libraries/"+movies+"/categorize", nil); status != http.StatusAccepted {
		t.Fatalf("POST categorize = %d %v", status, body)
	}
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := triggers(); got["Movies"] != "manual" || got["Shorts"] != "schedule" {
		t.Errorf("after Auto-categorize on Movies, Home triggers = %v, want manual on Movies only", got)
	}
}
