package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// resync syncs the reviewer's server again, so that collections created in
// the fake Plex reach the catalog.
func (e *authEnv) resync(t *testing.T, r reviewer) {
	t.Helper()
	ctx := context.Background()
	lib, err := r.tn.Library(ctx, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.catalog.StartSync(ctx, r.tn, lib.ConnectionID); err != nil {
		t.Fatal(err)
	}
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(catalog.SyncJobType, e.catalog.Sync)
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
}

// refusedStep is the step a refused add to Plex names in its error.
func refusedStep(body map[string]any) string {
	errs, _ := body["errors"].([]any)
	for _, e := range errs {
		if d, ok := e.(map[string]any); ok && d["location"] == "step" {
			s, _ := d["value"].(string)
			return s
		}
	}
	return ""
}

func TestAddToPlexApprovesThenApplies(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.collection + "/add-to-plex"

	status, body := e.review(t, r.s, "POST", path, nil)
	if status != http.StatusAccepted || body["started"] != true || body["approved"] != true {
		t.Fatalf("add to Plex = %d %v, want 202, approved and started", status, body)
	}
	if got := r.state(t, r.collection); got != "approved" {
		t.Errorf("state before the job = %s, want approved", got)
	}
	if e.creates() != 0 {
		t.Fatal("the request wrote to Plex; only the job may")
	}
	// A second click while the job is queued returns the same job.
	status, again := e.review(t, r.s, "POST", path, nil)
	if status != http.StatusAccepted || again["started"] != false || again["approved"] != false {
		t.Errorf("add again while queued = %d %v, want 202, not started", status, again)
	}

	e.drainApplies(t)
	if run := e.applyJob(t, r, body); run.Status != store.JobSucceeded {
		t.Fatalf("apply job = %s %q, want succeeded", run.Status, run.Error)
	}
	if got := r.state(t, r.collection); got != "applied" || e.creates() != 1 {
		t.Fatalf("state %s, creates %d; want applied and one create", got, e.creates())
	}

	// Already applied: the apply step refuses, and nothing is written.
	status, body = e.review(t, r.s, "POST", path, nil)
	if status != http.StatusConflict || refusedStep(body) != "apply" {
		t.Errorf("add an applied proposal = %d %v, want 409 at the apply step", status, body)
	}
	e.drainApplies(t)
	if e.creates() != 1 {
		t.Errorf("creates = %d, want 1", e.creates())
	}
}

func TestAddToPlexAnApprovedProposal(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	if status, _ := e.review(t, r.s, "POST", "/api/v1/proposals/"+r.collection+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve")
	}
	status, body := e.review(t, r.s, "POST", "/api/v1/proposals/"+r.collection+"/add-to-plex", nil)
	if status != http.StatusAccepted || body["started"] != true || body["approved"] != false {
		t.Errorf("add an approved proposal = %d %v, want 202 started without approving", status, body)
	}
}

func TestAddToPlexRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)

	// A playlist cannot be applied yet; it stays staged.
	status, body := e.review(t, r.s, "POST", "/api/v1/proposals/"+r.playlist+"/add-to-plex", nil)
	if status != http.StatusUnprocessableEntity || refusedStep(body) != "apply" {
		t.Errorf("add a playlist = %d %v, want 422 at the apply step", status, body)
	}
	if got := r.state(t, r.playlist); got != "staged" {
		t.Errorf("playlist state = %s, want still staged", got)
	}

	// A rejected proposal is not approved by this action.
	if err := r.tn.SetProposalState(ctx, r.collection, "staged", "rejected"); err != nil {
		t.Fatal(err)
	}
	status, body = e.review(t, r.s, "POST", "/api/v1/proposals/"+r.collection+"/add-to-plex", nil)
	if status != http.StatusConflict || refusedStep(body) != "approve" {
		t.Errorf("add a rejected proposal = %d %v, want 409 at the approve step", status, body)
	}
	if got := r.state(t, r.collection); got != "rejected" {
		t.Errorf("state = %s, want still rejected", got)
	}

	// Another user's proposal, and a shared user's collection proposal, are 404.
	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "POST", "/api/v1/proposals/"+r.collection+"/add-to-plex", nil); status != http.StatusNotFound {
		t.Errorf("another user adds = %d, want 404", status)
	}
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	if status, _ := e.review(t, friend.s, "POST", "/api/v1/proposals/"+friend.collection+"/add-to-plex", nil); status != http.StatusNotFound {
		t.Errorf("shared user adds a collection = %d, want 404", status)
	}
	if got := friend.state(t, friend.collection); got != "staged" || e.creates() != 0 {
		t.Errorf("friend's proposal %s, creates %d; want staged and no write", got, e.creates())
	}
}

func TestProposalWhy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.collection

	_, got := e.review(t, r.s, "GET", path, nil)
	why, _ := got["why"].(map[string]any)
	if why["type"] != "series" || why["source"] != "auto" || why["itemCount"] != float64(2) ||
		why["inCollectionCount"] != float64(0) || len(why["collections"].([]any)) != 0 {
		t.Errorf("why before any Plex collection = %v", why)
	}

	// Add it to Plex, then sync: its films are now in a Plex collection.
	if status, _ := e.review(t, r.s, "POST", path+"/add-to-plex", nil); status != http.StatusAccepted {
		t.Fatal("add to Plex")
	}
	e.drainApplies(t)
	e.resync(t, r)

	// A proposal's own collection is not a reason.
	_, got = e.review(t, r.s, "GET", path, nil)
	if why, _ := got["why"].(map[string]any); why["inCollectionCount"] != float64(0) || len(why["collections"].([]any)) != 0 {
		t.Errorf("why of the applied proposal = %v, want its own collection left out", why)
	}

	p, err := r.tn.CreateProposal(ctx, store.NewProposal{
		RunID: r.runID, Type: "director", Title: "Later", Explanation: "Same director", Target: "collection", ItemIDs: r.items[:3],
	})
	if err != nil {
		t.Fatal(err)
	}
	_, got = e.review(t, r.s, "GET", "/api/v1/proposals/"+p.ID, nil)
	why, _ = got["why"].(map[string]any)
	cols, _ := why["collections"].([]any)
	if why["type"] != "director" || why["explanation"] != "Same director" || why["itemCount"] != float64(3) ||
		why["inCollectionCount"] != float64(2) || len(cols) != 1 {
		t.Fatalf("why = %v, want 2 of 3 films in one collection", why)
	}
	if c, _ := cols[0].(map[string]any); c["title"] != "A collection" || c["itemCount"] != float64(2) {
		t.Errorf("collection = %v, want A collection holding 2", c)
	}
}
