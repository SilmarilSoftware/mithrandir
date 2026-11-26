package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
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
