package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// outputRunner runs every outputs job type, with retries.
func (e *authEnv) outputRunner(maxAttempts int) *jobs.Runner {
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: maxAttempts})
	runner.Register(outputs.ApplyJobType, e.outputs.Apply)
	runner.Register(outputs.ReconcileJobType, e.outputs.Reconcile)
	runner.Register(outputs.ResyncJobType, e.outputs.Resync)
	runner.Register(outputs.PullJobType, e.outputs.Pull)
	runner.Register(outputs.UpdateJobType, e.outputs.Update)
	runner.Register(outputs.DeleteJobType, e.outputs.Delete)
	runner.Register(outputs.NewMediaJobType, e.outputs.NewMedia)
	return runner
}

// runOutputJob queues one outputs job for the reviewer, runs the queue and
// returns how the run stands.
func (e *authEnv) runOutputJob(t *testing.T, r reviewer, runner *jobs.Runner, jobType, payload string) store.JobRun {
	t.Helper()
	ctx := context.Background()
	run, err := r.tn.EnqueueJob(ctx, jobType, []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if run, err = r.tn.JobRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	return run
}

// An outputs job whose proposal, output or library is gone, or whose
// payload cannot be read, fails on its first attempt: retrying cannot bring
// the target back.
func TestOutputJobsGiveUpOnWhatIsGone(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	runner := e.outputRunner(3)
	for _, c := range []struct {
		name, jobType, payload, err string
	}{
		{"apply of an unknown proposal", outputs.ApplyJobType, "no-such-proposal", "apply proposal"},
		{"reconcile of an unknown proposal", outputs.ReconcileJobType, "no-such-proposal", "reconcile proposal"},
		{"re-sync of an unknown output", outputs.ResyncJobType, "no-such-output", "managed output"},
		{"sync from Plex of an unknown output", outputs.PullJobType, "no-such-output", "managed output"},
		{"update of an unknown output", outputs.UpdateJobType, "no-such-output", "managed output"},
		{"delete of an unknown output", outputs.DeleteJobType, "no-such-output", "managed output"},
		{"new media that cannot be read", outputs.NewMediaJobType, "not json", "new media payload"},
		{"new media in an unknown library", outputs.NewMediaJobType, `{"libraryId":"no-such-library","itemIds":["x"]}`, "library"},
	} {
		run := e.runOutputJob(t, r, runner, c.jobType, c.payload)
		if run.Status != store.JobFailed || run.Attempts != 1 || !strings.Contains(run.Error, c.err) {
			t.Errorf("%s = %s after %d attempts (%q), want failed after 1 naming %q", c.name, run.Status, run.Attempts, run.Error, c.err)
		}
	}
}

// When Plex refuses or fails a write to a collection, the job says which
// collection it could not change. A refusal, which means the user is not
// the server owner, fails at once; an outage is worth another attempt.
func TestOutputJobsReportFailedPlexWrites(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, route string
		failure     fakeplex.Failure
		start       func(t *testing.T, e *authEnv, r reviewer, o store.ManagedOutput)
		jobType     string
		// want is queued for a failure worth retrying (after a backoff),
		// failed for one that is not.
		want store.JobStatus
		err  string
	}{
		{"update, Plex down", "PUT /library/collections/{id}/items", fakeplex.Unavailable, startEdit, outputs.UpdateJobType, store.JobQueued, `change the collection "`},
		{"update, not the owner", "PUT /library/collections/{id}/items", fakeplex.Forbidden, startEdit, outputs.UpdateJobType, store.JobFailed, "server owner"},
		{"update removing, Plex down", "DELETE /library/collections/{id}/items/{item}", fakeplex.Unavailable, startEdit, outputs.UpdateJobType, store.JobQueued, `change the collection "`},
		{"delete, Plex down", "DELETE /library/collections/{id}", fakeplex.Unavailable, startDelete, outputs.DeleteJobType, store.JobQueued, `delete the collection "`},
		{"delete, not the owner", "DELETE /library/collections/{id}", fakeplex.Forbidden, startDelete, outputs.DeleteJobType, store.JobFailed, "server owner"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newAuthEnv(t, testOrigin)
			r := e.newReviewer(t, "plex-a", fakeAccountToken)
			o := e.applyCollection(t, r)
			e.advance(time.Minute)
			e.plex.Fail(c.route, c.failure)
			c.start(t, e, r, o)
			if _, err := e.outputRunner(3).Drain(context.Background()); err != nil {
				t.Fatal(err)
			}
			run, err := r.tn.LatestJobRun(context.Background(), c.jobType, []byte(o.ID))
			if err != nil {
				t.Fatal(err)
			}
			if run.Status != c.want || run.Attempts != 1 || !strings.Contains(run.Error, c.err) {
				t.Errorf("job = %s after %d attempts (%q), want %s after 1 naming %q", run.Status, run.Attempts, run.Error, c.want, c.err)
			}
		})
	}
}

// startEdit asks for the collection to keep its first film, drop its
// second and gain a third.
func startEdit(t *testing.T, e *authEnv, r reviewer, o store.ManagedOutput) {
	t.Helper()
	if status, body := e.review(t, r.s, "PUT", "/api/v1/outputs/"+o.ID+"/items", map[string]any{"itemIds": []string{r.items[0], r.items[2]}}); status != http.StatusAccepted {
		t.Fatalf("PUT items = %d %v", status, body)
	}
}

func startDelete(t *testing.T, e *authEnv, r reviewer, o store.ManagedOutput) {
	t.Helper()
	if status, body := e.review(t, r.s, "DELETE", "/api/v1/outputs/"+o.ID, nil); status != http.StatusAccepted {
		t.Fatalf("DELETE = %d %v", status, body)
	}
}

// Outputs jobs that find nothing left to do end without writing to Plex: a
// reconcile of a proposal no longer in doubt, and new films for a library
// with no managed collections or that are no longer in it.
func TestOutputJobsWithNothingToDoEndQuietly(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	runner := e.outputRunner(3)
	newMedia := func(libraryID string, itemIDs ...string) string {
		b, err := json.Marshal(map[string]any{"libraryId": libraryID, "itemIds": itemIDs})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	before := len(e.plex.Writes())
	for _, c := range []struct{ name, jobType, payload string }{
		{"reconcile of a staged proposal", outputs.ReconcileJobType, r.collection},
		{"new films, no managed collections", outputs.NewMediaJobType, newMedia(r.libraryID, r.items[0])},
	} {
		if run := e.runOutputJob(t, r, runner, c.jobType, c.payload); run.Status != store.JobSucceeded {
			t.Errorf("%s = %s (%q), want succeeded", c.name, run.Status, run.Error)
		}
	}
	if w := e.writesSince(before); len(w) != 0 {
		t.Errorf("Plex writes = %v, want none", w)
	}
	e.applyCollection(t, r)
	before = len(e.plex.Writes())
	if run := e.runOutputJob(t, r, runner, outputs.NewMediaJobType, newMedia(r.libraryID, "no-such-item")); run.Status != store.JobSucceeded {
		t.Errorf("new media for films no longer in the library = %s (%q), want succeeded", run.Status, run.Error)
	}
	if w := e.writesSince(before); len(w) != 0 {
		t.Errorf("Plex writes = %v, want none", w)
	}
}
