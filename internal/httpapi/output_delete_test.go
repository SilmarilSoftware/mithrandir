package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// drainDeletes runs every queued output delete to the end, once each.
func (e *authEnv) drainDeletes(t *testing.T) {
	t.Helper()
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(outputs.DeleteJobType, e.outputs.Delete)
	if _, err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *authEnv) deleteJob(t *testing.T, r reviewer, outputID string) store.JobRun {
	t.Helper()
	run, err := r.tn.LatestJobRun(context.Background(), outputs.DeleteJobType, []byte(outputID))
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// recordCollection records the reviewer's collection proposal as applied
// with ratingKey as the collection's key, as an apply would, and returns
// its managed output.
func recordCollection(t *testing.T, r reviewer, ratingKey string) store.ManagedOutput {
	t.Helper()
	ctx := context.Background()
	if err := r.tn.SetProposalState(ctx, r.collection, "staged", "applying"); err != nil {
		t.Fatal(err)
	}
	if err := r.tn.RecordApplyResult(ctx, r.collection, ratingKey); err != nil {
		t.Fatal(err)
	}
	if err := r.tn.FinishApply(ctx, r.collection); err != nil {
		t.Fatal(err)
	}
	outs, err := r.tn.ManagedOutputs(ctx)
	if err != nil || len(outs) == 0 {
		t.Fatalf("ManagedOutputs = %v, %v", outs, err)
	}
	return outs[len(outs)-1]
}

func TestDeleteCollectionRemovesItFromPlex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID

	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "DELETE", path, nil); status != http.StatusNotFound {
		t.Errorf("another user DELETE = %d, want 404", status)
	}

	status, body := e.review(t, r.s, "DELETE", path, nil)
	if status != http.StatusAccepted || body["job"].(map[string]any)["type"] != "output.delete" || body["started"] != true {
		t.Fatalf("DELETE = %d %v", status, body)
	}
	// Asking again while it is queued returns the same job.
	if status, again := e.review(t, r.s, "DELETE", path, nil); status != http.StatusAccepted || again["started"] != false {
		t.Errorf("second DELETE = %d %v, want 202 with started false", status, again)
	}
	// An edit waits until the delete is done.
	if status, _ := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": r.items[:1]}); status != http.StatusConflict {
		t.Errorf("PUT items while deleting = %d, want 409", status)
	}
	// Nothing changes before the job runs.
	if status, _ := e.review(t, r.s, "GET", path, nil); status != http.StatusOK {
		t.Errorf("GET before the job = %d, want 200", status)
	}

	before := len(e.plex.Writes())
	e.drainDeletes(t)
	if run := e.deleteJob(t, r, o.ID); run.Status != "succeeded" {
		t.Fatalf("delete job = %+v", run)
	}
	if got := e.writesSince(before); len(got) != 1 || !strings.HasPrefix(got[0], "DELETE /library/sections/") || !strings.HasSuffix(got[0], "/collection/"+o.RatingKey) {
		t.Errorf("Plex writes = %v, want one collection delete", got)
	}
	if _, err := e.plexAs(t, r).CollectionItems(ctx, o.RatingKey); !errors.Is(err, plex.ErrNotFound) {
		t.Errorf("collection in Plex after delete: err = %v, want not found", err)
	}
	if status, _ := e.review(t, r.s, "GET", path, nil); status != http.StatusNotFound {
		t.Errorf("GET after delete = %d, want 404", status)
	}
	if _, list := e.review(t, r.s, "GET", "/api/v1/libraries/"+r.libraryID+"/outputs", nil); len(outputIDs(list)) != 0 {
		t.Errorf("outputs after delete = %v, want none", outputIDs(list))
	}
	if status, _ := e.review(t, r.s, "DELETE", path, nil); status != http.StatusNotFound {
		t.Errorf("DELETE after delete = %d, want 404", status)
	}
	// The films stay in the library.
	if items, err := r.tn.LibraryItems(ctx, r.libraryID); err != nil || len(items) == 0 {
		t.Errorf("library items after delete = %d, %v", len(items), err)
	}
}

func TestDeleteRefusesARatingKeyThatIsNotACollection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	movieKey := ratingKeys(t, r, r.items[0])[0]
	o := recordCollection(t, r, movieKey)

	if status, body := e.review(t, r.s, "DELETE", "/api/v1/outputs/"+o.ID, nil); status != http.StatusAccepted {
		t.Fatalf("DELETE = %d %v", status, body)
	}
	before := len(e.plex.Writes())
	e.drainDeletes(t)
	run := e.deleteJob(t, r, o.ID)
	if run.Status != "failed" || !strings.Contains(run.Error, "refused") || !strings.Contains(run.Error, "nothing was deleted") {
		t.Errorf("delete job = %+v, want refused", run)
	}
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("Plex writes = %v, want none", got)
	}
	if _, err := e.plexAs(t, r).Item(ctx, movieKey); err != nil {
		t.Errorf("the movie after a refused delete: %v", err)
	}
	// The output is not marked deleted.
	if status, _ := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); status != http.StatusOK {
		t.Errorf("GET after a refused delete = %d, want 200", status)
	}
}

func TestDeleteFollowsTheUsersRole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID

	// Queued as the owner, but Plex stops reporting them as the owner
	// before the job runs: nothing is deleted.
	if status, _ := e.review(t, r.s, "DELETE", path, nil); status != http.StatusAccepted {
		t.Fatal("DELETE")
	}
	conns, err := r.tn.PlexConnections(ctx)
	if err != nil || len(conns) != 1 {
		t.Fatalf("PlexConnections = %v, %v", conns, err)
	}
	conns[0].Role = store.PlexRoleShared
	if _, err := r.tn.SavePlexConnection(ctx, conns[0]); err != nil {
		t.Fatal(err)
	}
	before := len(e.plex.Writes())
	e.drainDeletes(t)
	if run := e.deleteJob(t, r, o.ID); run.Status != "failed" || !strings.Contains(run.Error, "server_owner_required") {
		t.Errorf("delete job = %+v, want server_owner_required", run)
	}
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("Plex writes = %v, want none", got)
	}
	if _, err := e.plexAs(t, r).CollectionItems(ctx, o.RatingKey); err != nil {
		t.Errorf("collection after a refused delete: %v", err)
	}
	if status, _ := e.review(t, r.s, "DELETE", path, nil); status != http.StatusNotFound {
		t.Errorf("shared user DELETE on a collection = %d, want 404", status)
	}
}

func TestDeleteWaitsForARunningUpdate(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID
	if status, _ := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": r.items[:1]}); status != http.StatusAccepted {
		t.Fatal("PUT items")
	}
	if status, _ := e.review(t, r.s, "DELETE", path, nil); status != http.StatusConflict {
		t.Errorf("DELETE while an update is queued = %d, want 409", status)
	}
}

func TestDeleteCollectionAlreadyGoneFromPlex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)

	// Someone deletes the collection in Plex first.
	if err := e.plexWriter(t, r).DeleteCollection(ctx, o.RatingKey); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.review(t, r.s, "DELETE", "/api/v1/outputs/"+o.ID, nil); status != http.StatusAccepted {
		t.Fatal("DELETE")
	}
	before := len(e.plex.Writes())
	e.drainDeletes(t)
	if run := e.deleteJob(t, r, o.ID); run.Status != "succeeded" {
		t.Errorf("delete job = %+v, want succeeded", run)
	}
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("Plex writes = %v, want none", got)
	}
	if status, _ := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); status != http.StatusNotFound {
		t.Errorf("GET after delete = %d, want 404", status)
	}
}

func TestDeletePlaylistUsesTheUsersOwnPlaylist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	pw := e.plexAs(t, r).(plex.UserPlaylists)
	pl, err := pw.CreatePlaylist(ctx, "A playlist", ratingKeys(t, r, r.items[:2]...))
	if err != nil {
		t.Fatal(err)
	}
	keep, err := pw.CreatePlaylist(ctx, "Another playlist", ratingKeys(t, r, r.items[:1]...))
	if err != nil {
		t.Fatal(err)
	}
	o := recordPlaylist(t, r, pl.RatingKey)

	if status, body := e.review(t, r.s, "DELETE", "/api/v1/outputs/"+o.ID, nil); status != http.StatusAccepted {
		t.Fatalf("DELETE = %d %v", status, body)
	}
	before := len(e.plex.Writes())
	e.drainDeletes(t)
	if run := e.deleteJob(t, r, o.ID); run.Status != "succeeded" {
		t.Fatalf("delete job = %+v", run)
	}
	if got, want := e.writesSince(before), []string{"DELETE /playlists/" + pl.RatingKey}; !slices.Equal(got, want) {
		t.Errorf("Plex writes = %v, want %v", got, want)
	}
	left, err := pw.Playlists(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, p := range left {
		keys = append(keys, p.RatingKey)
	}
	if !slices.Equal(keys, []string{keep.RatingKey}) {
		t.Errorf("playlists left = %v, want only %s", keys, keep.RatingKey)
	}
	if status, _ := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); status != http.StatusNotFound {
		t.Errorf("GET after delete = %d, want 404", status)
	}
}
