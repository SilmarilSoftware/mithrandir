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

// drainOutputs runs every queued apply and reconcile once, with no retries.
func (e *authEnv) drainOutputs(t *testing.T) {
	t.Helper()
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(outputs.ApplyJobType, e.outputs.Apply)
	runner.Register(outputs.ReconcileJobType, e.outputs.Reconcile)
	if _, err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// dropCreateAnswers makes Plex do each create but lose its answer.
func (e *authEnv) dropCreateAnswers() (restore func()) {
	base := e.plexTransport
	e.plexTransport = roundTripFunc(func(rq *http.Request) (*http.Response, error) {
		resp, err := base.RoundTrip(rq)
		if err == nil && rq.Method == http.MethodPost {
			_ = resp.Body.Close()
			return nil, errors.New("connection reset")
		}
		return resp, err
	})
	return func() { e.plexTransport = base }
}

func TestReconcileAfterACrashAfterTheWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.collection
	if status, _ := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve")
	}
	// The apply is left uncertain and queues a reconcile, which finds the
	// collection Plex made.
	restore := e.dropCreateAnswers()
	_, body := e.review(t, r.s, "POST", path+"/apply", nil)
	e.drainOutputs(t)
	restore()
	if run := e.applyJob(t, r, body); run.Status != store.JobFailed || !strings.Contains(run.Error, "not known") {
		t.Errorf("apply job = %s %q, want failed as uncertain", run.Status, run.Error)
	}
	if got := r.state(t, r.collection); got != "applied" {
		t.Errorf("state = %s, want applied", got)
	}
	outs, err := r.tn.ManagedOutputs(ctx)
	if err != nil || len(outs) != 1 || outs[0].Title != "A collection" || outs[0].LastProposalID != r.collection {
		t.Fatalf("ManagedOutputs = %v, %v; want the found collection", outs, err)
	}
	if key, err := r.tn.ApplyResult(ctx, r.collection); err != nil || key != outs[0].RatingKey {
		t.Errorf("ApplyResult = %q, %v; want %q", key, err, outs[0].RatingKey)
	}
	if e.creates() != 1 {
		t.Errorf("creates = %d, want 1", e.creates())
	}
}

func TestReconcileAfterACrashBeforeTheWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	// The process stopped after the claim and before the create.
	for _, mv := range [][2]string{{"staged", "approved"}, {"approved", "applying"}} {
		if err := r.tn.SetProposalState(ctx, r.collection, mv[0], mv[1]); err != nil {
			t.Fatal(err)
		}
	}
	// Plex has a collection with the same title but other items: not ours.
	other, err := r.tn.CreateProposal(ctx, store.NewProposal{RunID: r.runID, Type: "series", Title: "A collection", Target: "collection", ItemIDs: r.items[:1]})
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := e.review(t, r.s, "POST", "/api/v1/proposals/"+other.ID+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve the lookalike")
	}
	e.review(t, r.s, "POST", "/api/v1/proposals/"+other.ID+"/apply", nil)
	e.drainApplies(t)
	if got := r.state(t, other.ID); got != "applied" || e.creates() != 1 {
		t.Fatalf("lookalike: state %s, creates %d", got, e.creates())
	}

	// Startup moves the abandoned claim aside and queues its reconcile.
	n, err := e.outputs.RecoverApplies(ctx)
	if err != nil || n != 1 {
		t.Fatalf("RecoverApplies = %d, %v; want 1", n, err)
	}
	if got := r.state(t, r.collection); got != "apply_uncertain" {
		t.Fatalf("state after startup = %s, want apply_uncertain", got)
	}
	e.drainOutputs(t)
	if got := r.state(t, r.collection); got != "approved" {
		t.Fatalf("state after reconcile = %s, want approved", got)
	}
	if e.creates() != 1 {
		t.Errorf("reconcile wrote to Plex: creates = %d", e.creates())
	}

	// Back to approved, it applies normally.
	_, body := e.review(t, r.s, "POST", "/api/v1/proposals/"+r.collection+"/apply", nil)
	e.drainOutputs(t)
	if run := e.applyJob(t, r, body); run.Status != store.JobSucceeded || r.state(t, r.collection) != "applied" || e.creates() != 2 {
		t.Errorf("apply after reconcile: job %s %q, state %s, creates %d", run.Status, run.Error, r.state(t, r.collection), e.creates())
	}
	// Nothing is left to recover, and the user cannot skip the reconcile.
	if n, err := e.outputs.RecoverApplies(ctx); err != nil || n != 0 {
		t.Errorf("RecoverApplies again = %d, %v; want 0", n, err)
	}
}

func TestUncertainProposalCannotBeReapprovedByHand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	for _, mv := range [][2]string{{"staged", "approved"}, {"approved", "applying"}, {"applying", "apply_uncertain"}} {
		if err := r.tn.SetProposalState(ctx, r.collection, mv[0], mv[1]); err != nil {
			t.Fatal(err)
		}
	}
	if status, _ := e.review(t, r.s, "POST", "/api/v1/proposals/"+r.collection+"/state", map[string]any{"state": "approved"}); status != http.StatusConflict {
		t.Errorf("re-approve an uncertain proposal = %d, want 409", status)
	}
}
