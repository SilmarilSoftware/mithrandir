package httpapi

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// resyncLater runs a sync of the reviewer's server to the end, a minute
// later.
func (e *authEnv) resyncLater(t *testing.T, r reviewer) {
	t.Helper()
	e.advance(time.Minute)
	e.resync(t, r)
}

// plexWriter is a client for the reviewer's server, as its owner, for a
// test to change Plex behind Mithrandir's back.
func (e *authEnv) plexWriter(t *testing.T, r reviewer) plex.CollectionWriter {
	t.Helper()
	return e.plexAs(t, r).(plex.CollectionWriter)
}

// plexAs is a client for the reviewer's server with the reviewer's own
// server token.
func (e *authEnv) plexAs(t *testing.T, r reviewer) plex.PMS {
	t.Helper()
	conns, err := r.tn.PlexConnections(context.Background())
	if err != nil || len(conns) != 1 {
		t.Fatalf("PlexConnections = %v, %v", conns, err)
	}
	token, err := e.sealer.Open(conns[0].ServerTokenSealed, connections.ServerTokenAD(conns[0].ID))
	if err != nil {
		t.Fatal(err)
	}
	pms, err := e.outputs.NewPMS(conns[0].BaseURL, string(token))
	if err != nil {
		t.Fatal(err)
	}
	return pms
}

// applyCollection approves and applies the reviewer's collection proposal a
// minute later and returns its managed output.
func (e *authEnv) applyCollection(t *testing.T, r reviewer) store.ManagedOutput {
	t.Helper()
	path := "/api/v1/proposals/" + r.collection
	if status, _ := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve")
	}
	e.advance(time.Minute)
	if status, body := e.review(t, r.s, "POST", path+"/apply", nil); status != http.StatusAccepted {
		t.Fatalf("apply = %d %v", status, body)
	}
	e.drainApplies(t)
	outs, err := r.tn.ManagedOutputs(context.Background())
	if err != nil || len(outs) == 0 {
		t.Fatalf("ManagedOutputs = %v, %v", outs, err)
	}
	return outs[len(outs)-1]
}

// recordPlaylist records the reviewer's playlist proposal as applied, as a
// playlist apply would, and returns its managed output.
func recordPlaylist(t *testing.T, r reviewer, ratingKey string) store.ManagedOutput {
	t.Helper()
	ctx := context.Background()
	if err := r.tn.SetProposalState(ctx, r.playlist, "staged", "applying"); err != nil {
		t.Fatal(err)
	}
	if err := r.tn.RecordApplyResult(ctx, r.playlist, ratingKey); err != nil {
		t.Fatal(err)
	}
	if err := r.tn.FinishApply(ctx, r.playlist); err != nil {
		t.Fatal(err)
	}
	outs, err := r.tn.ManagedOutputs(ctx)
	if err != nil || len(outs) == 0 {
		t.Fatalf("ManagedOutputs = %v, %v", outs, err)
	}
	return outs[len(outs)-1]
}

func outputIDs(body map[string]any) []string {
	list, _ := body["outputs"].([]any)
	out := []string{}
	for _, o := range list {
		out = append(out, o.(map[string]any)["id"].(string))
	}
	return out
}

func idsOf(v any) []string {
	list, _ := v.([]any)
	out := []string{}
	for _, it := range list {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

func TestOutputListAndDetailShowDriftFromPlex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)

	status, list := e.review(t, r.s, "GET", "/api/v1/libraries/"+r.libraryID+"/outputs", nil)
	if status != http.StatusOK || !slices.Equal(outputIDs(list), []string{o.ID}) {
		t.Fatalf("list = %d %v, want the applied collection", status, list)
	}
	row := list["outputs"].([]any)[0].(map[string]any)
	wantURL := "https://app.plex.tv/desktop/#!/server/" + ownedServer + "/details?key=%2Flibrary%2Fmetadata%2F" + o.RatingKey
	if row["kind"] != "collection" || row["title"] != "A collection" || row["itemCount"] != float64(2) ||
		row["plexUrl"] != wantURL || row["lastSyncedAt"] == nil || !slices.Equal(idsOf(row["posters"]), r.items[:2]) {
		t.Errorf("list row = %v", row)
	}

	lib, err := r.tn.Library(ctx, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	libraryTitle := lib.Title
	if libraryTitle == "" {
		t.Fatal("the test library has no title")
	}

	path := "/api/v1/outputs/" + o.ID
	drift := func() map[string]any {
		t.Helper()
		status, body := e.review(t, r.s, "GET", path, nil)
		if status != http.StatusOK {
			t.Fatalf("GET %s = %d %v", path, status, body)
		}
		if !slices.Equal(idsOf(body["items"]), r.items[:2]) || body["proposalId"] != r.collection ||
			body["plexUrl"] != wantURL || body["libraryTitle"] != libraryTitle {
			t.Errorf("detail = %v", body)
		}
		return body["drift"].(map[string]any)
	}

	// No sync has read Plex since the apply wrote it.
	if d := drift(); d["status"] != "unknown" {
		t.Errorf("drift before a sync = %v, want unknown", d)
	}

	// The next sync sees it as written.
	e.resyncLater(t, r)
	if d := drift(); d["status"] != "in_sync" || d["checkedAt"] == nil ||
		len(idsOf(d["inPlexOnly"])) != 0 || len(idsOf(d["notInPlex"])) != 0 {
		t.Errorf("drift after a sync = %v, want in_sync", d)
	}

	// Someone swaps a film in Plex.
	stored, err := r.tn.LibraryItems(ctx, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	keyOf := map[string]string{}
	for _, it := range stored {
		keyOf[it.ID] = it.RatingKey
	}
	w := e.plexWriter(t, r)
	if err := w.RemoveFromCollection(ctx, o.RatingKey, keyOf[r.items[1]]); err != nil {
		t.Fatal(err)
	}
	if err := w.AddToCollection(ctx, o.RatingKey, []string{keyOf[r.items[2]]}); err != nil {
		t.Fatal(err)
	}
	e.resyncLater(t, r)
	d := drift()
	if d["status"] != "drifted" || !slices.Equal(idsOf(d["inPlexOnly"]), r.items[2:3]) ||
		!slices.Equal(idsOf(d["notInPlex"]), r.items[1:2]) {
		t.Errorf("drift after a swap = %v, want items[2] in Plex only and items[1] not in Plex", d)
	}

	// Someone deletes it in Plex.
	if err := w.DeleteCollection(ctx, o.RatingKey); err != nil {
		t.Fatal(err)
	}
	e.resyncLater(t, r)
	if d := drift(); d["status"] != "missing" {
		t.Errorf("drift after a delete = %v, want missing", d)
	}
}

func TestOutputsFollowTheUsersRoleAndTenancy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	col := e.applyCollection(t, r)
	e.advance(time.Minute)
	pl := recordPlaylist(t, r, "playlist-1")
	listPath := "/api/v1/libraries/" + r.libraryID + "/outputs"

	if _, list := e.review(t, r.s, "GET", listPath, nil); !slices.Equal(outputIDs(list), []string{pl.ID, col.ID}) {
		t.Errorf("owner list = %v, want the playlist then the collection", list)
	}
	status, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+pl.ID, nil)
	if status != http.StatusOK || body["kind"] != "playlist" || body["drift"].(map[string]any)["status"] != "unknown" {
		t.Errorf("owner GET playlist = %d %v, want unknown drift", status, body)
	}

	// Another user's IDs are 404.
	other := e.signInWithPlex(t, "plex-b")
	for _, p := range []string{listPath, "/api/v1/outputs/" + col.ID, "/api/v1/outputs/" + pl.ID} {
		if status, _ := e.review(t, other, "GET", p, nil); status != http.StatusNotFound {
			t.Errorf("another user GET %s = %d, want 404", p, status)
		}
	}

	// Plex stops reporting them as the owner: the collection is gone for
	// them, their playlist stays.
	conns, err := r.tn.PlexConnections(ctx)
	if err != nil || len(conns) != 1 {
		t.Fatalf("PlexConnections = %v, %v", conns, err)
	}
	conns[0].Role = store.PlexRoleShared
	if _, err := r.tn.SavePlexConnection(ctx, conns[0]); err != nil {
		t.Fatal(err)
	}
	if _, list := e.review(t, r.s, "GET", listPath, nil); !slices.Equal(outputIDs(list), []string{pl.ID}) {
		t.Errorf("shared user list = %v, want only the playlist", list)
	}
	if status, _ := e.review(t, r.s, "GET", "/api/v1/outputs/"+col.ID, nil); status != http.StatusNotFound {
		t.Errorf("shared user GET collection = %d, want 404", status)
	}
	if status, _ := e.review(t, r.s, "GET", "/api/v1/outputs/"+pl.ID, nil); status != http.StatusOK {
		t.Errorf("shared user GET playlist = %d, want 200", status)
	}

	// A gone library hides its outputs.
	if _, err := r.tn.MarkGoneLibraries(ctx, conns[0].ID, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{listPath, "/api/v1/outputs/" + pl.ID} {
		if status, _ := e.review(t, r.s, "GET", p, nil); status != http.StatusNotFound {
			t.Errorf("gone library GET %s = %d, want 404", p, status)
		}
	}
}

func TestOutputDetailShowsPlaylistDriftFromTheUsersMirror(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	pw := e.plexAs(t, r).(plex.UserPlaylists)
	keys := ratingKeys(t, r, r.items[0], r.items[1], r.items[2])
	e.advance(time.Minute)
	pl, err := pw.CreatePlaylist(ctx, "A playlist", keys[:2])
	if err != nil {
		t.Fatal(err)
	}
	o := recordPlaylist(t, r, pl.RatingKey)

	path := "/api/v1/outputs/" + o.ID
	drift := func() map[string]any {
		t.Helper()
		status, body := e.review(t, r.s, "GET", path, nil)
		if status != http.StatusOK || !slices.Equal(idsOf(body["items"]), r.items[:2]) {
			t.Fatalf("GET %s = %d %v", path, status, body)
		}
		return body["drift"].(map[string]any)
	}

	// No sync has read Plex since Mithrandir wrote it.
	if d := drift(); d["status"] != "unknown" {
		t.Errorf("drift before a sync = %v, want unknown", d)
	}

	// The next sync sees it as written.
	e.resyncLater(t, r)
	if d := drift(); d["status"] != "in_sync" || d["checkedAt"] == nil ||
		len(idsOf(d["inPlexOnly"])) != 0 || len(idsOf(d["notInPlex"])) != 0 {
		t.Errorf("drift after a sync = %v, want in_sync", d)
	}

	// Someone swaps a film in Plex.
	entries, err := pw.PlaylistItems(ctx, pl.RatingKey)
	if err != nil || len(entries) != 2 {
		t.Fatalf("PlaylistItems = %v, %v", entries, err)
	}
	if err := pw.RemoveFromPlaylist(ctx, pl.RatingKey, entries[1].PlaylistItemID); err != nil {
		t.Fatal(err)
	}
	if err := pw.AddToPlaylist(ctx, pl.RatingKey, keys[2:3]); err != nil {
		t.Fatal(err)
	}
	e.resyncLater(t, r)
	d := drift()
	if d["status"] != "drifted" || !slices.Equal(idsOf(d["inPlexOnly"]), r.items[2:3]) ||
		!slices.Equal(idsOf(d["notInPlex"]), r.items[1:2]) {
		t.Errorf("drift after a swap = %v, want items[2] in Plex only and items[1] not in Plex", d)
	}

	// Someone deletes it in Plex.
	if err := pw.DeletePlaylist(ctx, pl.RatingKey); err != nil {
		t.Fatal(err)
	}
	e.resyncLater(t, r)
	if d := drift(); d["status"] != "missing" {
		t.Errorf("drift after a delete = %v, want missing", d)
	}
}
