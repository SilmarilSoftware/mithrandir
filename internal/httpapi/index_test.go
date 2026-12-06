package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestLibraryIndexRoute(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/libraries/" + r.libraryID + "/index"
	get := func(want string) map[string]any {
		t.Helper()
		status, body := e.review(t, r.s, "GET", path, nil)
		if status != http.StatusOK || body["state"] != want {
			t.Fatalf("GET = %d %v, want state %s", status, body, want)
		}
		return body
	}

	// No embed model is picked: no index, and why.
	body := get("none")
	if body["unavailable"] != index.ErrNoModel.Error() || body["model"] != nil || body["job"] != nil ||
		body["itemsEmbedded"] != float64(0) || body["itemsTotal"] != float64(0) {
		t.Errorf("GET with no embed model = %v", body)
	}

	if _, err := e.st.BootstrapAIProvider(ctx, store.AIProvider{ID: "prov-1", Type: ai.TypeOllama, Name: "Local", BaseURL: "http://ollama.invalid"},
		map[string]string{ai.ModelRoleEmbed: "nomic-embed-text"}); err != nil {
		t.Fatal(err)
	}
	body = get("none")
	if body["unavailable"] != nil || body["model"] != "nomic-embed-text" {
		t.Errorf("GET with an embed model = %v", body)
	}

	// A queued job is building, and so is a running one that has
	// embedded part of the library.
	queued, _, err := e.index.Start(ctx, r.tn, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	if job, _ := get("building")["job"].(map[string]any); job["id"] != queued.ID || job["status"] != "queued" {
		t.Errorf("GET while queued: job = %v", job)
	}
	if _, ok, err := e.st.ReceiveJob(ctx); err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	idx, err := r.tn.StartEmbeddingIndex(ctx, r.libraryID, "fp", len(r.items), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.tn.SaveEmbeddings(ctx, idx.ID, r.embeddings(t, r.items[:1], 1)); err != nil {
		t.Fatal(err)
	}
	body = get("building")
	if job, _ := body["job"].(map[string]any); job["status"] != "running" ||
		body["itemsEmbedded"] != float64(1) || body["itemsTotal"] != float64(len(r.items)) ||
		body["remainingSeconds"] != nil {
		t.Errorf("GET while running = %v", body)
	}
	// Once the job has run a while, the time left follows its pace: one
	// film in 100 seconds leaves 100 seconds for each film still to do.
	if err := e.st.ReportJobProgress(ctx, queued.ID, 1, int64(len(r.items))); err != nil {
		t.Fatal(err)
	}
	e.advance(100 * time.Second)
	if body = get("building"); body["remainingSeconds"] != float64(100*(len(r.items)-1)) {
		t.Errorf("GET after 100 s: remainingSeconds = %v, want %d", body["remainingSeconds"], 100*(len(r.items)-1))
	}

	// A failed run says why and keeps its partial count.
	if err := e.st.FinishJob(ctx, queued.ID, "embed: connection refused"); err != nil {
		t.Fatal(err)
	}
	body = get("failed")
	if body["error"] != "embed: connection refused" || body["job"] != nil || body["itemsEmbedded"] != float64(1) || body["readyAt"] != nil {
		t.Errorf("GET after a failed run = %v", body)
	}

	// The next run publishes the index.
	again, _, err := e.index.Start(ctx, r.tn, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := e.st.ReceiveJob(ctx); err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	idx, err = r.tn.StartEmbeddingIndex(ctx, r.libraryID, "fp", len(r.items), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.tn.SaveEmbeddings(ctx, idx.ID, r.embeddings(t, r.items[1:], 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.tn.PublishEmbeddingIndex(ctx, idx.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.st.FinishJob(ctx, again.ID, ""); err != nil {
		t.Fatal(err)
	}
	body = get("ready")
	if body["itemsEmbedded"] != float64(len(r.items)) || body["itemsTotal"] != float64(len(r.items)) ||
		body["readyAt"] == nil || body["error"] != nil {
		t.Errorf("GET when ready = %v", body)
	}

	// Another user's library is 404.
	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "GET", path, nil); status != http.StatusNotFound {
		t.Errorf("another user GET = %d, want 404", status)
	}
}

// embeddings returns an embedding to save for each of the reviewer's items
// of ids, with the vector.
func (r reviewer) embeddings(t *testing.T, ids []string, vector ...float32) []store.ItemEmbedding {
	t.Helper()
	items, err := r.tn.LibraryItemsByID(context.Background(), r.libraryID, ids)
	if err != nil || len(items) != len(ids) {
		t.Fatalf("LibraryItemsByID = %d items, %v; want %d", len(items), err, len(ids))
	}
	out := make([]store.ItemEmbedding, len(items))
	for i, it := range items {
		out[i] = store.ItemEmbedding{ItemID: it.ID, DetailsID: it.DetailsID, ContentHash: "h", Vector: vector}
	}
	return out
}
