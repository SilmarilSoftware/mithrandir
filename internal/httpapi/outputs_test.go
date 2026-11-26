package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const createRoute = "POST /library/collections"

// drainApplies runs every queued apply once, with no retries.
func (e *authEnv) drainApplies(t *testing.T) {
	t.Helper()
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(outputs.ApplyJobType, e.outputs.Apply)
	if _, err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// creates counts the collection creates the fake Plex received.
func (e *authEnv) creates() int {
	n := 0
	for _, w := range e.plex.Writes() {
		if w.Route == createRoute {
			n++
		}
	}
	return n
}

func (e *authEnv) applyJob(t *testing.T, r reviewer, body map[string]any) store.JobRun {
	t.Helper()
	job, _ := body["job"].(map[string]any)
	id, _ := job["id"].(string)
	run, err := r.tn.JobRun(context.Background(), id)
	if err != nil {
		t.Fatalf("job of %v: %v", body, err)
	}
	return run
}

func (r reviewer) state(t *testing.T, id string) string {
	t.Helper()
	pr, err := r.tn.Proposal(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return pr.State
}

func TestApplyCreatesTheCollectionOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.collection

	if status, _ := e.review(t, r.s, "POST", path+"/apply", nil); status != http.StatusConflict {
		t.Errorf("apply a staged proposal = %d, want 409", status)
	}
	status, approved := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "approved"})
	if status != http.StatusOK {
		t.Fatalf("approve = %d", status)
	}
	if _, ok := approved["plexUrl"]; ok {
		t.Errorf("approved proposal has plexUrl %v, want none before applying", approved["plexUrl"])
	}
	status, body := e.review(t, r.s, "POST", path+"/apply", nil)
	if status != http.StatusAccepted || body["started"] != true {
		t.Fatalf("apply = %d %v, want 202 started", status, body)
	}
	if _, again := e.review(t, r.s, "POST", path+"/apply", nil); again["started"] != false {
		t.Errorf("apply while queued = %v, want the same job, not started", again)
	}
	if e.creates() != 0 {
		t.Fatal("the request wrote to Plex; only the job may")
	}

	e.drainApplies(t)
	if run := e.applyJob(t, r, body); run.Status != store.JobSucceeded {
		t.Fatalf("apply job = %s %q, want succeeded", run.Status, run.Error)
	}
	if got := r.state(t, r.collection); got != "applied" {
		t.Errorf("state = %s, want applied", got)
	}
	outs, err := r.tn.ManagedOutputs(ctx)
	if err != nil || len(outs) != 1 {
		t.Fatalf("ManagedOutputs = %v, %v; want one", outs, err)
	}
	o := outs[0]
	if o.Kind != "collection" || o.LibraryID != r.libraryID || o.Title != "A collection" || o.LastProposalID != r.collection {
		t.Errorf("managed output = %+v", o)
	}
	if key, err := r.tn.ApplyResult(ctx, r.collection); err != nil || key != o.RatingKey {
		t.Errorf("ApplyResult = %q, %v; want %q", key, err, o.RatingKey)
	}
	want := "https://app.plex.tv/desktop/#!/server/" + ownedServer + "/details?key=%2Flibrary%2Fmetadata%2F" + o.RatingKey
	if _, got := e.review(t, r.s, "GET", path, nil); got["plexUrl"] != want {
		t.Errorf("applied proposal plexUrl = %v, want %s", got["plexUrl"], want)
	}
	writes := e.plex.Writes()
	if e.creates() != 1 || len(writes) != 1 || writes[0].Query.Get("title") != "A collection" ||
		strings.Count(writes[0].Query.Get("uri"), ",") != 1 {
		t.Errorf("Plex writes = %+v, want one create with both items", writes)
	}

	// Applying again is refused, and a stray rerun of the job writes nothing.
	if status, _ := e.review(t, r.s, "POST", path+"/apply", nil); status != http.StatusConflict {
		t.Errorf("apply an applied proposal = %d, want 409", status)
	}
	if _, err := r.tn.EnqueueJob(ctx, outputs.ApplyJobType, []byte(r.collection)); err != nil {
		t.Fatal(err)
	}
	e.drainApplies(t)
	if e.creates() != 1 {
		t.Errorf("creates after a rerun = %d, want 1", e.creates())
	}

	// Playlists are not applied yet.
	if status, _ := e.review(t, r.s, "POST", "/api/v1/proposals/"+r.playlist+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve playlist")
	}
	if status, _ := e.review(t, r.s, "POST", "/api/v1/proposals/"+r.playlist+"/apply", nil); status != http.StatusUnprocessableEntity {
		t.Errorf("apply a playlist = %d, want 422", status)
	}
	// Another user's proposal is 404.
	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "POST", path+"/apply", nil); status != http.StatusNotFound {
		t.Errorf("another user applies = %d, want 404", status)
	}
}

func TestApplyFailureAfterTheWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.collection
	if status, _ := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve")
	}
	// Plex creates the collection, but its answer never arrives.
	base := e.plexTransport
	e.plexTransport = roundTripFunc(func(rq *http.Request) (*http.Response, error) {
		resp, err := base.RoundTrip(rq)
		if err == nil && rq.Method == http.MethodPost {
			_ = resp.Body.Close()
			return nil, errors.New("connection reset")
		}
		return resp, err
	})
	_, body := e.review(t, r.s, "POST", path+"/apply", nil)
	e.drainApplies(t)

	if run := e.applyJob(t, r, body); run.Status != store.JobFailed || !strings.Contains(run.Error, "not known") {
		t.Errorf("apply job = %s %q, want failed as uncertain", run.Status, run.Error)
	}
	if got := r.state(t, r.collection); got != "apply_uncertain" {
		t.Errorf("state = %s, want apply_uncertain", got)
	}
	// A retry never writes a second collection.
	e.plexTransport = base
	if _, err := r.tn.EnqueueJob(ctx, outputs.ApplyJobType, []byte(r.collection)); err != nil {
		t.Fatal(err)
	}
	e.drainApplies(t)
	if e.creates() != 1 {
		t.Errorf("creates = %d, want 1", e.creates())
	}
	if outs, _ := r.tn.ManagedOutputs(ctx); len(outs) != 0 {
		t.Errorf("managed outputs = %v, want none for an uncertain apply", outs)
	}
}

func TestApplyResumesFromTheRecordedState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	if err := r.tn.SetProposalState(ctx, r.collection, "staged", "approved"); err != nil {
		t.Fatal(err)
	}
	if err := r.tn.SetProposalState(ctx, r.collection, "approved", "applying"); err != nil {
		t.Fatal(err)
	}

	// The write happened and its result was recorded, then the process
	// stopped: the job only records the output.
	if err := r.tn.RecordApplyResult(ctx, r.collection, "9001"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.tn.EnqueueJob(ctx, outputs.ApplyJobType, []byte(r.collection)); err != nil {
		t.Fatal(err)
	}
	e.drainApplies(t)
	outs, err := r.tn.ManagedOutputs(ctx)
	if err != nil || len(outs) != 1 || outs[0].RatingKey != "9001" || r.state(t, r.collection) != "applied" {
		t.Errorf("after resume: outputs %v, %v, state %s", outs, err, r.state(t, r.collection))
	}

	// A claim with no recorded result may or may not have reached Plex.
	p, err := r.tn.CreateProposal(ctx, store.NewProposal{RunID: r.runID, Type: "series", Title: "Claimed", Target: "collection", ItemIDs: r.items[:1]})
	if err != nil {
		t.Fatal(err)
	}
	for _, mv := range [][2]string{{"staged", "approved"}, {"approved", "applying"}} {
		if err := r.tn.SetProposalState(ctx, p.ID, mv[0], mv[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.tn.EnqueueJob(ctx, outputs.ApplyJobType, []byte(p.ID)); err != nil {
		t.Fatal(err)
	}
	e.drainApplies(t)
	if got := r.state(t, p.ID); got != "apply_uncertain" || e.creates() != 0 {
		t.Errorf("abandoned claim: state %s, creates %d; want apply_uncertain and no write", got, e.creates())
	}
}

func TestApplyNeedsTheServerOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)

	// A shared user's collection proposal does not exist for them.
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	if status, _ := e.review(t, friend.s, "POST", "/api/v1/proposals/"+friend.collection+"/apply", nil); status != http.StatusNotFound {
		t.Errorf("shared user applies a collection = %d, want 404", status)
	}

	// The owner queues an apply, then Plex stops reporting them as the
	// owner before the job runs.
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.collection
	if status, _ := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve")
	}
	_, body := e.review(t, r.s, "POST", path+"/apply", nil)
	conns, err := r.tn.PlexConnections(ctx)
	if err != nil || len(conns) != 1 {
		t.Fatalf("PlexConnections = %v, %v", conns, err)
	}
	conns[0].Role = store.PlexRoleShared
	if _, err := r.tn.SavePlexConnection(ctx, conns[0]); err != nil {
		t.Fatal(err)
	}
	e.drainApplies(t)

	if run := e.applyJob(t, r, body); run.Status != store.JobFailed || !strings.Contains(run.Error, "server_owner_required") {
		t.Errorf("apply job = %s %q, want failed with server_owner_required", run.Status, run.Error)
	}
	if got := r.state(t, r.collection); got != "approved" || e.creates() != 0 {
		t.Errorf("state %s, creates %d; want approved and no write", got, e.creates())
	}
}

func TestGoneLibraryIsHiddenAndItsProposalsCannotApply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.collection
	if status, _ := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatalf("approve = %d", status)
	}
	status, body := e.review(t, r.s, "POST", path+"/apply", nil)
	if status != http.StatusAccepted {
		t.Fatalf("apply = %d %v, want 202", status, body)
	}

	// Before the queued apply runs, a sync no longer sees the section.
	lib, err := r.tn.Library(ctx, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := r.tn.MarkGoneLibraries(ctx, lib.ConnectionID, nil); err != nil || n != 1 {
		t.Fatalf("MarkGoneLibraries = %d, %v", n, err)
	}

	if _, list := e.review(t, r.s, "GET", "/api/v1/libraries", nil); len(list["libraries"].([]any)) != 0 {
		t.Errorf("libraries = %v, want the gone library left out", list["libraries"])
	}
	for _, p := range []string{
		"/api/v1/libraries/" + r.libraryID + "/items",
		"/api/v1/libraries/" + r.libraryID + "/proposals",
		"/api/v1/libraries/" + r.libraryID + "/conversations",
		"/api/v1/libraries/" + r.libraryID + "/index",
		"/api/v1/libraries/" + r.libraryID + "/categorize",
		path,
	} {
		if status, _ := e.review(t, r.s, "GET", p, nil); status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, status)
		}
	}
	if status, _ := e.review(t, r.s, "POST", path+"/apply", nil); status != http.StatusNotFound {
		t.Errorf("apply in a gone library = %d, want 404", status)
	}

	e.drainApplies(t)
	if run := e.applyJob(t, r, body); run.Status != store.JobFailed {
		t.Errorf("queued apply = %s, want failed", run.Status)
	}
	if e.creates() != 0 {
		t.Errorf("creates = %d, want no write to Plex", e.creates())
	}
	if got := r.state(t, r.collection); got != "approved" {
		t.Errorf("state = %s, want still approved", got)
	}
}
