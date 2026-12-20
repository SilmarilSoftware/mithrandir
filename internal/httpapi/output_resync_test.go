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

// drainResyncs runs every queued output re-sync to the end, once each.
func (e *authEnv) drainResyncs(t *testing.T) {
	t.Helper()
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(outputs.ResyncJobType, e.outputs.Resync)
	if _, err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// resyncJob returns the latest re-sync of the output, or ok false if none
// was ever queued.
func (e *authEnv) resyncJob(t *testing.T, r reviewer, outputID string) (run store.JobRun, ok bool) {
	t.Helper()
	run, err := r.tn.LatestJobRun(context.Background(), outputs.ResyncJobType, []byte(outputID))
	if errors.Is(err, store.ErrNotFound) {
		return run, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return run, true
}

// syncThenAfterSync syncs the reviewer's server a minute later and runs the
// outputs service's after-sync step, as the app does.
func (e *authEnv) syncThenAfterSync(t *testing.T, r reviewer) {
	t.Helper()
	e.resyncLater(t, r)
	lib, err := r.tn.Library(context.Background(), r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.outputs.AfterSync(context.Background(), r.tn, lib.ConnectionID, []string{lib.ID}); err != nil {
		t.Fatal(err)
	}
}

func collectionKeys(t *testing.T, e *authEnv, r reviewer, ratingKey string) []string {
	t.Helper()
	items, err := e.plexAs(t, r).CollectionItems(context.Background(), ratingKey)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, m := range items {
		keys = append(keys, m.RatingKey)
	}
	slices.Sort(keys)
	return keys
}

func TestResyncPutsACollectionBackInLine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID + "/resync"
	keys := ratingKeys(t, r, r.items[0], r.items[1], r.items[2])

	// Someone swaps a film in Plex.
	pw := e.plexWriter(t, r)
	if err := pw.RemoveFromCollection(ctx, o.RatingKey, keys[0]); err != nil {
		t.Fatal(err)
	}
	if err := pw.AddToCollection(ctx, o.RatingKey, keys[2:3]); err != nil {
		t.Fatal(err)
	}
	e.advance(time.Minute)

	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "POST", path, nil); status != http.StatusNotFound {
		t.Errorf("another user POST = %d, want 404", status)
	}
	status, body := e.review(t, r.s, "POST", path, nil)
	if status != http.StatusAccepted || body["job"].(map[string]any)["type"] != "output.resync" || body["started"] != true {
		t.Fatalf("POST resync = %d %v", status, body)
	}
	if status, again := e.review(t, r.s, "POST", path, nil); status != http.StatusAccepted || again["started"] != false {
		t.Errorf("second POST = %d %v, want 202 with started false", status, again)
	}

	before := len(e.plex.Writes())
	e.drainResyncs(t)
	if run, _ := e.resyncJob(t, r, o.ID); run.Status != "succeeded" {
		t.Fatalf("re-sync job = %+v", run)
	}
	wantWrites := []string{
		"DELETE /library/collections/" + o.RatingKey + "/items/" + keys[2],
		"PUT /library/collections/" + o.RatingKey + "/items",
	}
	if got := e.writesSince(before); !slices.Equal(got, wantWrites) {
		t.Errorf("Plex writes = %v, want %v", got, wantWrites)
	}
	if got, want := collectionKeys(t, e, r, o.RatingKey), slices.Sorted(slices.Values(keys[:2])); !slices.Equal(got, want) {
		t.Errorf("Plex holds %v, want %v", got, want)
	}
	after, err := r.tn.ManagedOutput(ctx, o.ID)
	if err != nil || !after.LastSyncedAt.After(o.LastSyncedAt) {
		t.Errorf("lastSyncedAt = %v (%v), want after %v", after.LastSyncedAt, err, o.LastSyncedAt)
	}

	// Nothing left to change: a second run writes nothing.
	e.advance(time.Minute)
	if status, _ := e.review(t, r.s, "POST", path, nil); status != http.StatusAccepted {
		t.Fatal("POST resync again")
	}
	before = len(e.plex.Writes())
	e.drainResyncs(t)
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("Plex writes with nothing to change = %v", got)
	}
	if again, _ := r.tn.ManagedOutput(ctx, o.ID); !again.LastSyncedAt.Equal(after.LastSyncedAt) {
		t.Errorf("lastSyncedAt moved to %v without a write", again.LastSyncedAt)
	}
}

// A sync that finds an output changed in Plex says so and writes nothing:
// the user picks Sync from Plex or Sync to Plex.
func TestSyncShowsAChangeButNeverWritesIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)

	// Someone removes a film in Plex; the next sync sees it.
	keys := ratingKeys(t, r, r.items[0])
	if err := e.plexWriter(t, r).RemoveFromCollection(ctx, o.RatingKey, keys[0]); err != nil {
		t.Fatal(err)
	}
	before := len(e.plex.Writes())
	e.syncThenAfterSync(t, r)
	if run, ok := e.resyncJob(t, r, o.ID); ok {
		t.Errorf("re-sync after Plex changed = %+v, want none", run)
	}
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("Plex writes after the sync = %v, want none", got)
	}
	if _, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); body["drift"].(map[string]any)["status"] != "drifted" {
		t.Errorf("drift = %v, want drifted", body["drift"])
	}

	// Sync to Plex puts the film back.
	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/resync", nil); status != http.StatusAccepted {
		t.Fatal("POST resync")
	}
	e.drainResyncs(t)
	if got, want := collectionKeys(t, e, r, o.RatingKey), slices.Sorted(slices.Values(ratingKeys(t, r, r.items[:2]...))); !slices.Equal(got, want) {
		t.Errorf("Plex holds %v after the re-sync, want %v", got, want)
	}
}

// A collection whose titles all left the library has nothing to put back:
// Sync to Plex fails, says why and writes nothing.
func TestResyncOfAnEmptiedCollectionChangesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	// A sync that saw none of the library's items, as when Plex removed them all.
	if _, err := r.tn.FinishLibrarySync(ctx, r.libraryID, "sync-saw-nothing", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	if status, body := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/resync", nil); status != http.StatusAccepted {
		t.Fatalf("POST resync = %d %v", status, body)
	}
	before := len(e.plex.Writes())
	e.drainResyncs(t)
	run, _ := e.resyncJob(t, r, o.ID)
	want := `none of the titles recorded for the collection "A collection" are in the library, so nothing was changed`
	if run.Status != store.JobFailed || !strings.Contains(run.Error, want) {
		t.Errorf("re-sync = %s %q, want failed saying %q", run.Status, run.Error, want)
	}
	if w := e.writesSince(before); len(w) != 0 {
		t.Errorf("Plex writes = %v, want none", w)
	}
}

func TestResyncWaitsForAnUpdateOrDelete(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID

	if status, _ := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": r.items[:1]}); status != http.StatusAccepted {
		t.Fatal("PUT items")
	}
	if status, _ := e.review(t, r.s, "POST", path+"/resync", nil); status != http.StatusConflict {
		t.Errorf("POST resync during an update = %d, want 409", status)
	}
	e.drainUpdates(t)
	if status, _ := e.review(t, r.s, "DELETE", path, nil); status != http.StatusAccepted {
		t.Fatal("DELETE")
	}
	if status, _ := e.review(t, r.s, "POST", path+"/resync", nil); status != http.StatusConflict {
		t.Errorf("POST resync during a delete = %d, want 409", status)
	}
}

func TestResyncFollowsTheUsersRole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	keys := ratingKeys(t, r, r.items[0])
	if err := e.plexWriter(t, r).RemoveFromCollection(ctx, o.RatingKey, keys[0]); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/resync", nil); status != http.StatusAccepted {
		t.Fatal("POST resync")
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
	before := len(e.plex.Writes())
	e.drainResyncs(t)
	if run, _ := e.resyncJob(t, r, o.ID); run.Status != "failed" || !strings.Contains(run.Error, "server_owner_required") {
		t.Errorf("re-sync job = %+v, want server_owner_required", run)
	}
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("Plex writes = %v, want none", got)
	}
	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/resync", nil); status != http.StatusNotFound {
		t.Errorf("shared user POST on a collection = %d, want 404", status)
	}
}

func TestResyncPlaylistUsesTheUsersOwnPlaylist(t *testing.T) {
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

	// Someone adds a film to the playlist in Plex.
	if err := pw.AddToPlaylist(ctx, pl.RatingKey, keys[2:3]); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/resync", nil); status != http.StatusAccepted {
		t.Fatal("POST resync")
	}
	e.drainResyncs(t)
	entries, err := pw.PlaylistItems(ctx, pl.RatingKey)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, en := range entries {
		got = append(got, en.Item.RatingKey)
	}
	if !slices.Equal(got, keys[:2]) {
		t.Errorf("playlist holds %v, want %v", got, keys[:2])
	}
}

func TestResyncDropsFilmsThatLeftTheLibrary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)

	// A sync no longer sees the second film.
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

	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+o.ID+"/resync", nil); status != http.StatusAccepted {
		t.Fatal("POST resync")
	}
	e.drainResyncs(t)
	if run, _ := e.resyncJob(t, r, o.ID); run.Status != "succeeded" {
		t.Fatalf("re-sync job = %+v", run)
	}
	if got, want := collectionKeys(t, e, r, o.RatingKey), ratingKeys(t, r, r.items[0]); !slices.Equal(got, want) {
		t.Errorf("Plex holds %v, want only %v", got, want)
	}
	// Seen again, the film does not come back into the output.
	for _, it := range stored {
		if it.ID == r.items[1] {
			if _, err := r.tn.SaveLibraryItems(ctx, r.libraryID, "sync-back", []store.CatalogItem{it.CatalogItem}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); !slices.Equal(idsOf(body["items"]), r.items[:1]) {
		t.Errorf("recorded items = %v, want only %v", idsOf(body["items"]), r.items[:1])
	}
}
