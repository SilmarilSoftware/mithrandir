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
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// drainPulls runs every queued sync from Plex to the end, once each.
func (e *authEnv) drainPulls(t *testing.T) {
	t.Helper()
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(outputs.PullJobType, e.outputs.Pull)
	if _, err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// pullJob returns the latest sync from Plex of the output.
func (e *authEnv) pullJob(t *testing.T, r reviewer, outputID string) store.JobRun {
	t.Helper()
	run, err := r.tn.LatestJobRun(context.Background(), outputs.PullJobType, []byte(outputID))
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestPullKeepsACollectionsPlexEdits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID + "/pull"
	keys := ratingKeys(t, r, r.items[0], r.items[1], r.items[2])

	// Someone swaps a film in Plex, and a sync sees it.
	pw := e.plexWriter(t, r)
	if err := pw.RemoveFromCollection(ctx, o.RatingKey, keys[0]); err != nil {
		t.Fatal(err)
	}
	if err := pw.AddToCollection(ctx, o.RatingKey, keys[2:3]); err != nil {
		t.Fatal(err)
	}
	e.syncThenAfterSync(t, r)
	e.advance(time.Minute)

	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "POST", path, nil); status != http.StatusNotFound {
		t.Errorf("another user POST = %d, want 404", status)
	}
	status, body := e.review(t, r.s, "POST", path, nil)
	if status != http.StatusAccepted || body["job"].(map[string]any)["type"] != "output.pull" || body["started"] != true {
		t.Fatalf("POST pull = %d %v", status, body)
	}
	if status, again := e.review(t, r.s, "POST", path, nil); status != http.StatusAccepted || again["started"] != false {
		t.Errorf("second POST = %d %v, want 202 with started false", status, again)
	}

	before := len(e.plex.Writes())
	e.drainPulls(t)
	if run := e.pullJob(t, r, o.ID); run.Status != "succeeded" {
		t.Fatalf("pull job = %+v", run)
	}
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("Plex writes = %v, want none", got)
	}
	_, body = e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil)
	if got, want := slices.Sorted(slices.Values(idsOf(body["items"]))), slices.Sorted(slices.Values(r.items[1:3])); !slices.Equal(got, want) {
		t.Errorf("recorded items = %v, want what Plex holds, %v", got, want)
	}
	// The last sync saw the change it kept, so it is in step at once, and
	// nothing claims Mithrandir wrote to Plex.
	if drift := body["drift"].(map[string]any); drift["status"] != "in_sync" {
		t.Errorf("drift after the pull = %v, want in_sync", drift)
	}
	after, err := r.tn.ManagedOutput(ctx, o.ID)
	if err != nil || !after.LastSyncedAt.Equal(o.LastSyncedAt) {
		t.Errorf("lastSyncedAt = %v (%v), want %v unchanged", after.LastSyncedAt, err, o.LastSyncedAt)
	}

	// With nothing new in Plex, a second pull changes nothing.
	e.advance(time.Minute)
	if status, _ := e.review(t, r.s, "POST", path, nil); status != http.StatusAccepted {
		t.Fatal("POST pull again")
	}
	e.drainPulls(t)
	if again, _ := r.tn.ManagedOutput(ctx, o.ID); !again.LastSyncedAt.Equal(after.LastSyncedAt) {
		t.Errorf("lastSyncedAt moved to %v without a change", again.LastSyncedAt)
	}

	// A change no sync has seen yet: the last sync no longer speaks for the
	// output, so drift waits for the next one, which finds them in step.
	if err := pw.RemoveFromCollection(ctx, o.RatingKey, keys[2]); err != nil {
		t.Fatal(err)
	}
	e.advance(time.Minute)
	if status, _ := e.review(t, r.s, "POST", path, nil); status != http.StatusAccepted {
		t.Fatal("POST pull after another change")
	}
	e.drainPulls(t)
	_, body = e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil)
	if got := idsOf(body["items"]); !slices.Equal(got, r.items[1:2]) {
		t.Errorf("recorded items = %v, want %v", got, r.items[1:2])
	}
	if drift := body["drift"].(map[string]any); drift["status"] != "unknown" {
		t.Errorf("drift after a pull the last sync did not see = %v, want unknown", drift)
	}
	e.syncThenAfterSync(t, r)
	if _, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); body["drift"].(map[string]any)["status"] != "in_sync" {
		t.Errorf("drift after the next sync = %v, want in_sync", body["drift"])
	}
}

func TestPullKeepsAPlaylistsOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	pw := e.plexAs(t, r)
	keys := ratingKeys(t, r, r.items[0], r.items[1], r.items[2])
	pl, err := pw.CreatePlaylist(ctx, "A playlist", keys[:2])
	if err != nil {
		t.Fatal(err)
	}
	o := recordPlaylist(t, r, pl.RatingKey)
	if err := pw.AddToPlaylist(ctx, pl.RatingKey, keys[2:3]); err != nil {
		t.Fatal(err)
	}

	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/pull", nil); status != http.StatusAccepted {
		t.Fatal("POST pull")
	}
	e.drainPulls(t)
	if _, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); !slices.Equal(idsOf(body["items"]), r.items[:3]) {
		t.Errorf("recorded items = %v, want %v in Plex's order", idsOf(body["items"]), r.items[:3])
	}
}

// The two directions never run side by side, and neither runs during an
// update or delete.
func TestPullAndResyncWaitForEachOther(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID

	if status, _ := e.review(t, r.s, "POST", path+"/pull", nil); status != http.StatusAccepted {
		t.Fatal("POST pull")
	}
	if status, body := e.review(t, r.s, "POST", path+"/resync", nil); status != http.StatusConflict || !strings.Contains(body["detail"].(string), "sync from Plex") {
		t.Errorf("POST resync during a pull = %d %v, want 409", status, body)
	}
	e.drainPulls(t)
	if status, _ := e.review(t, r.s, "POST", path+"/resync", nil); status != http.StatusAccepted {
		t.Fatal("POST resync")
	}
	if status, body := e.review(t, r.s, "POST", path+"/pull", nil); status != http.StatusConflict || !strings.Contains(body["detail"].(string), "sync to Plex") {
		t.Errorf("POST pull during a re-sync = %d %v, want 409", status, body)
	}
	e.drainResyncs(t)

	if status, _ := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": r.items[:1]}); status != http.StatusAccepted {
		t.Fatal("PUT items")
	}
	if status, _ := e.review(t, r.s, "POST", path+"/pull", nil); status != http.StatusConflict {
		t.Errorf("POST pull during an update = %d, want 409", status)
	}
	e.drainUpdates(t)
	if status, _ := e.review(t, r.s, "DELETE", path, nil); status != http.StatusAccepted {
		t.Fatal("DELETE")
	}
	if status, _ := e.review(t, r.s, "POST", path+"/pull", nil); status != http.StatusConflict {
		t.Errorf("POST pull during a delete = %d, want 409", status)
	}
}

// A film Plex holds that the library's last sync did not see cannot be
// recorded, so the pull records nothing and says to sync first.
func TestPullRefusesAFilmNotSyncedYet(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)

	// A sync no longer sees the second film, which Plex still holds.
	stored, err := r.tn.LibraryItems(ctx, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	var seen []store.CatalogItem
	for _, it := range stored {
		if it.ID != r.items[1] {
			seen = append(seen, it.CatalogItem)
		}
	}
	if _, err := r.tn.SaveLibraryItems(ctx, r.libraryID, "sync-gone", seen); err != nil {
		t.Fatal(err)
	}
	if _, err := r.tn.FinishLibrarySync(ctx, r.libraryID, "sync-gone", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}

	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/pull", nil); status != http.StatusAccepted {
		t.Fatal("POST pull")
	}
	e.drainPulls(t)
	if run := e.pullJob(t, r, o.ID); run.Status != "failed" || !strings.Contains(run.Error, "sync the library") {
		t.Errorf("pull job = %+v, want failed asking for a sync", run)
	}
	if after, _ := r.tn.ManagedOutput(ctx, o.ID); !after.LastSyncedAt.Equal(o.LastSyncedAt) {
		t.Errorf("lastSyncedAt moved to %v on a failed pull", after.LastSyncedAt)
	}
}

func TestPullFollowsTheUsersRole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/pull", nil); status != http.StatusAccepted {
		t.Fatal("POST pull")
	}
	// Plex stops reporting them as the owner before the job runs.
	conns, err := r.tn.PlexConnections(ctx)
	if err != nil || len(conns) != 1 {
		t.Fatalf("PlexConnections = %v, %v", conns, err)
	}
	conns[0].Role = store.PlexRoleShared
	if _, err := r.tn.SavePlexConnection(ctx, conns[0]); err != nil {
		t.Fatal(err)
	}
	e.drainPulls(t)
	if run := e.pullJob(t, r, o.ID); run.Status != "failed" || !strings.Contains(run.Error, "server_owner_required") {
		t.Errorf("pull job = %+v, want server_owner_required", run)
	}
	if _, err := r.tn.ManagedOutput(ctx, o.ID); errors.Is(err, store.ErrNotFound) {
		t.Error("the output went missing")
	}
}

// A collection deleted in Plex cannot be read, so the pull fails for good
// and records nothing.
func TestPullOfACollectionGoneFromPlex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	if err := e.plexWriter(t, r).DeleteCollection(ctx, o.RatingKey); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/pull", nil); status != http.StatusAccepted {
		t.Fatal("POST pull")
	}
	e.drainPulls(t)
	if run := e.pullJob(t, r, o.ID); run.Status != "failed" || !strings.Contains(run.Error, "no longer in Plex") {
		t.Errorf("pull job = %+v, want failed: no longer in Plex", run)
	}
	if _, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); len(idsOf(body["items"])) != 2 {
		t.Errorf("recorded items = %v, want the two still recorded", idsOf(body["items"]))
	}
}
