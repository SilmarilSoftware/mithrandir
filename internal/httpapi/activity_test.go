package httpapi

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// activityKinds reads the user's activity, newest first, as kinds.
func (e *authEnv) activityKinds(t *testing.T, r reviewer) ([]string, []map[string]any) {
	t.Helper()
	status, body := e.review(t, r.s, "GET", "/api/v1/activity", nil)
	if status != http.StatusOK {
		t.Fatalf("activity = %d %v", status, body)
	}
	var kinds []string
	var entries []map[string]any
	for _, v := range body["entries"].([]any) {
		entry := v.(map[string]any)
		kinds = append(kinds, entry["kind"].(string))
		entries = append(entries, entry)
	}
	return kinds, entries
}

func TestActivityListsChangesAndOffersUndo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	col := e.applyCollection(t, r)
	e.advance(time.Minute)
	if _, err := r.tn.SetAutoApply(ctx, col.ID, true); err != nil {
		t.Fatal(err)
	}
	e.advance(time.Minute)
	newFilm := r.items[4]
	e.useCategorizeModel(t, pickStep(titlesOf(t, r)[newFilm], 1))
	if err := e.outputs.QueueNewMedia(ctx, r.tn, r.libraryID, []string{newFilm}); err != nil {
		t.Fatal(err)
	}
	e.drainNewMedia(t)

	kinds, entries := e.activityKinds(t, r)
	if want := []string{"auto_added", "auto_apply_on", "created"}; !slices.Equal(kinds, want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	added := entries[0]
	films := added["addedFilms"].([]any)
	if added["automatic"] != true || added["outputId"] != col.ID || added["title"] != "A collection" || added["autoAdditionId"] == nil ||
		len(films) != 1 || films[0].(map[string]any)["title"] != titlesOf(t, r)[newFilm] {
		t.Errorf("auto addition = %v", added)
	}
	if created := entries[2]; created["added"] != 2.0 || created["automatic"] != false || created["target"] != "collection" {
		t.Errorf("created = %v, want two films by the person", created)
	}

	other := e.newReviewer(t, "plex-friend", "fake-friend-token")
	if kinds, _ := e.activityKinds(t, other); len(kinds) != 0 {
		t.Errorf("another user's activity = %v, want none", kinds)
	}

	// Undo from the entry takes the film out, which is a change of its own.
	e.advance(time.Minute)
	undo := "/api/v1/auto-additions/" + added["autoAdditionId"].(string) + "/undo"
	if status, body := e.review(t, r.s, "POST", undo, nil); status != http.StatusAccepted {
		t.Fatalf("undo = %d %v", status, body)
	}
	e.drainUpdates(t)
	kinds, entries = e.activityKinds(t, r)
	if want := []string{"edited", "auto_added", "auto_apply_on", "created"}; !slices.Equal(kinds, want) {
		t.Fatalf("kinds after undo = %v, want %v", kinds, want)
	}
	if removed := entries[0]["removedFilms"].([]any); len(removed) != 1 || entries[0]["automatic"] != false {
		t.Errorf("edit = %v, want the film removed by the person", entries[0])
	}
	if entries[1]["undone"] != true || entries[1]["autoAdditionId"] != nil {
		t.Errorf("auto addition after undo = %v, want undone and no undo", entries[1])
	}

	// Pages of two, then the rest.
	status, page := e.review(t, r.s, "GET", "/api/v1/activity?limit=2", nil)
	if status != http.StatusOK || len(page["entries"].([]any)) != 2 || page["next"] == nil {
		t.Fatalf("first page = %d %v", status, page)
	}
	status, page = e.review(t, r.s, "GET", "/api/v1/activity?limit=3&cursor="+url.QueryEscape(page["next"].(string)), nil)
	if status != http.StatusOK || len(page["entries"].([]any)) != 2 || page["next"] != nil {
		t.Errorf("last page = %d %v, want the two oldest and no next", status, page)
	}
	if status, _ := e.review(t, r.s, "GET", "/api/v1/activity?cursor=nope", nil); status != http.StatusUnprocessableEntity {
		t.Errorf("bad cursor = %d, want 422", status)
	}

	// Collection changes show only while Plex reports the user as the
	// server owner, as the collections do.
	conns, err := r.tn.PlexConnections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	shared := conns[0]
	shared.Role = store.PlexRoleShared
	if _, err := r.tn.SavePlexConnection(ctx, shared); err != nil {
		t.Fatal(err)
	}
	if kinds, _ := e.activityKinds(t, r); len(kinds) != 0 {
		t.Errorf("kinds as a shared user = %v, want none", kinds)
	}
}

// A Sync to Plex that fails part way and then succeeds records one entry
// with the films both runs wrote, though the second found less to do.
func TestActivityRecordsAResyncThatFailedPartWay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	keys := ratingKeys(t, r, r.items[0], r.items[1], r.items[2])
	titles := titlesOf(t, r)
	pw := e.plexWriter(t, r)
	if err := pw.RemoveFromCollection(ctx, o.RatingKey, keys[0]); err != nil {
		t.Fatal(err)
	}
	if err := pw.AddToCollection(ctx, o.RatingKey, keys[2:3]); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/outputs/" + o.ID + "/resync"
	resync := func(want store.JobStatus) {
		t.Helper()
		e.advance(time.Minute)
		if status, body := e.review(t, r.s, "POST", path, nil); status != http.StatusAccepted {
			t.Fatalf("POST resync = %d %v", status, body)
		}
		e.drainResyncs(t)
		if run, _ := e.resyncJob(t, r, o.ID); run.Status != want {
			t.Fatalf("re-sync job = %+v, want %s", run, want)
		}
	}

	// The first run takes the extra film out, then cannot put the missing
	// one back; the second has only that left to do.
	e.plex.Fail("PUT /library/collections/{id}/items", fakeplex.Unavailable)
	resync("failed")
	e.plex.Fail("PUT /library/collections/{id}/items", fakeplex.None)
	resync("succeeded")

	kinds, entries := e.activityKinds(t, r)
	if want := []string{"synced_to_plex", "created"}; !slices.Equal(kinds, want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	title := func(films any) []string {
		var out []string
		for _, f := range films.([]any) {
			out = append(out, f.(map[string]any)["title"].(string))
		}
		return out
	}
	if got := entries[0]; !slices.Equal(title(got["addedFilms"]), []string{titles[r.items[0]]}) ||
		!slices.Equal(title(got["removedFilms"]), []string{titles[r.items[2]]}) {
		t.Errorf("sync entry = %v, want %q back in and %q out", got, titles[r.items[0]], titles[r.items[2]])
	}
}
