package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

const createPlaylistRoute = "POST /playlists"

// playlistCreates counts the playlist creates the fake Plex received.
func (e *authEnv) playlistCreates() int {
	n := 0
	for _, w := range e.plex.Writes() {
		if w.Route == createPlaylistRoute {
			n++
		}
	}
	return n
}

// playlistsOf maps the titles of the reviewer's own Plex playlists to their
// movies' rating keys, as Plex holds them.
func (e *authEnv) playlistsOf(t *testing.T, r reviewer) map[string][]string {
	t.Helper()
	ctx := context.Background()
	pms := e.plexAs(t, r).(plex.UserPlaylists)
	pls, err := pms.Playlists(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, p := range pls {
		items, err := pms.PlaylistItems(ctx, p.RatingKey)
		if err != nil {
			t.Fatal(err)
		}
		keys := []string{}
		for _, it := range items {
			keys = append(keys, it.Movie.RatingKey)
		}
		out[p.Title] = keys
	}
	return out
}

func TestAddToPlexCreatesTheUsersOwnPlaylist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	owner := e.newReviewer(t, "plex-a", fakeAccountToken)
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	path := "/api/v1/proposals/" + friend.playlist

	status, body := e.review(t, friend.s, "POST", path+"/add-to-plex", nil)
	if status != http.StatusAccepted || body["approved"] != true || body["started"] != true {
		t.Fatalf("add a playlist = %d %v, want 202 approved and started", status, body)
	}
	if len(e.plex.Writes()) != 0 {
		t.Fatal("the request wrote to Plex; only the job may")
	}

	e.drainApplies(t)
	if run := e.applyJob(t, friend, body); run.Status != store.JobSucceeded {
		t.Fatalf("apply job = %s %q, want succeeded", run.Status, run.Error)
	}
	if got := friend.state(t, friend.playlist); got != "applied" {
		t.Errorf("state = %s, want applied", got)
	}
	outs, err := friend.tn.ManagedOutputs(ctx)
	if err != nil || len(outs) != 1 {
		t.Fatalf("ManagedOutputs = %v, %v; want one", outs, err)
	}
	o := outs[0]
	if o.Kind != "playlist" || o.LibraryID != friend.libraryID || o.Title != "A playlist" || o.LastProposalID != friend.playlist {
		t.Errorf("managed output = %+v", o)
	}
	if key, err := friend.tn.ApplyResult(ctx, friend.playlist); err != nil || key != o.RatingKey {
		t.Errorf("ApplyResult = %q, %v; want %q", key, err, o.RatingKey)
	}

	// One playlist create, made with the friend's own token: the playlist
	// is in their account and not the owner's, and no collection was made.
	writes := e.plex.Writes()
	if len(writes) != 1 || writes[0].Route != createPlaylistRoute || writes[0].Query.Get("title") != "A playlist" ||
		strings.Count(writes[0].Query.Get("uri"), ",") != 1 {
		t.Errorf("Plex writes = %+v, want one playlist create with both items", writes)
	}
	if got := e.playlistsOf(t, friend)["A playlist"]; len(got) != 2 {
		t.Errorf("friend's Plex playlist holds %v, want two movies", got)
	}
	if _, ok := e.playlistsOf(t, owner)["A playlist"]; ok {
		t.Error("the playlist was made in the owner's account")
	}

	want := "https://app.plex.tv/desktop/#!/server/" + ownedServer + "/playlist?key=%2Fplaylists%2F" + o.RatingKey
	if _, got := e.review(t, friend.s, "GET", path, nil); got["plexUrl"] != want {
		t.Errorf("applied playlist plexUrl = %v, want %s", got["plexUrl"], want)
	}
	if _, got := e.review(t, friend.s, "GET", "/api/v1/outputs/"+o.ID, nil); got["plexUrl"] != want {
		t.Errorf("managed playlist plexUrl = %v, want %s", got["plexUrl"], want)
	}

	// Applying again is refused; another user's playlist proposal is 404.
	if status, _ := e.review(t, friend.s, "POST", path+"/apply", nil); status != http.StatusConflict {
		t.Errorf("apply an applied playlist = %d, want 409", status)
	}
	if status, _ := e.review(t, owner.s, "POST", path+"/add-to-plex", nil); status != http.StatusNotFound {
		t.Errorf("the owner adds the friend's playlist = %d, want 404", status)
	}

	// The owner's own playlist proposal applies the same way, in their account.
	if status, _ := e.review(t, owner.s, "POST", "/api/v1/proposals/"+owner.playlist+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve the owner's playlist")
	}
	if status, body := e.review(t, owner.s, "POST", "/api/v1/proposals/"+owner.playlist+"/apply", nil); status != http.StatusAccepted {
		t.Fatalf("owner applies a playlist = %d %v", status, body)
	}
	e.drainApplies(t)
	if got := owner.state(t, owner.playlist); got != "applied" || e.playlistCreates() != 2 || e.creates() != 0 {
		t.Errorf("owner's playlist %s, playlist creates %d, collection creates %d; want applied, 2, 0", got, e.playlistCreates(), e.creates())
	}
	if got := e.playlistsOf(t, owner)["A playlist"]; len(got) != 2 {
		t.Errorf("owner's Plex playlist holds %v, want two movies", got)
	}
}

func TestReconcileFindsTheUsersOwnPlaylist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	path := "/api/v1/proposals/" + friend.playlist
	if status, _ := e.review(t, friend.s, "POST", path+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve")
	}
	// Plex makes the playlist but the answer is lost: the apply is left
	// uncertain, and the reconcile finds the playlist among the friend's.
	restore := e.dropCreateAnswers()
	_, body := e.review(t, friend.s, "POST", path+"/apply", nil)
	e.drainOutputs(t)
	restore()
	if run := e.applyJob(t, friend, body); run.Status != store.JobFailed || !strings.Contains(run.Error, "not known") {
		t.Errorf("apply job = %s %q, want failed as uncertain", run.Status, run.Error)
	}
	if got := friend.state(t, friend.playlist); got != "applied" {
		t.Errorf("state = %s, want applied", got)
	}
	outs, err := friend.tn.ManagedOutputs(ctx)
	if err != nil || len(outs) != 1 || outs[0].Kind != "playlist" || outs[0].LastProposalID != friend.playlist {
		t.Fatalf("ManagedOutputs = %v, %v; want the found playlist", outs, err)
	}
	if key, err := friend.tn.ApplyResult(ctx, friend.playlist); err != nil || key != outs[0].RatingKey {
		t.Errorf("ApplyResult = %q, %v; want %q", key, err, outs[0].RatingKey)
	}
	if e.playlistCreates() != 1 {
		t.Errorf("playlist creates = %d, want 1", e.playlistCreates())
	}
}

func TestReconcileLooksOnlyAtTheUsersOwnPlaylists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	owner := e.newReviewer(t, "plex-a", fakeAccountToken)
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")

	// The owner has a playlist with the same title and movies, in their own
	// account.
	if status, _ := e.review(t, owner.s, "POST", "/api/v1/proposals/"+owner.playlist+"/add-to-plex", nil); status != http.StatusAccepted {
		t.Fatal("owner adds their playlist")
	}
	e.drainApplies(t)
	if got := owner.state(t, owner.playlist); got != "applied" {
		t.Fatalf("owner's playlist = %s, want applied", got)
	}

	// The friend's apply stopped after the claim and before the create.
	for _, mv := range [][2]string{{"staged", "approved"}, {"approved", "applying"}} {
		if err := friend.tn.SetProposalState(ctx, friend.playlist, mv[0], mv[1]); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := e.outputs.RecoverApplies(ctx); err != nil || n != 1 {
		t.Fatalf("RecoverApplies = %d, %v; want 1", n, err)
	}
	e.drainOutputs(t)
	if got := friend.state(t, friend.playlist); got != "approved" {
		t.Fatalf("state after reconcile = %s, want approved: the owner's playlist is not the friend's", got)
	}
	if e.playlistCreates() != 1 {
		t.Errorf("reconcile wrote to Plex: playlist creates = %d", e.playlistCreates())
	}

	// Back to approved, it applies into the friend's account.
	_, body := e.review(t, friend.s, "POST", "/api/v1/proposals/"+friend.playlist+"/apply", nil)
	e.drainOutputs(t)
	if run := e.applyJob(t, friend, body); run.Status != store.JobSucceeded || friend.state(t, friend.playlist) != "applied" {
		t.Errorf("apply after reconcile: job %s %q, state %s", run.Status, run.Error, friend.state(t, friend.playlist))
	}
	got := e.playlistsOf(t, friend)
	if keys, ok := got["A playlist"]; !ok || !slices.Equal(keys, e.playlistsOf(t, owner)["A playlist"]) {
		t.Errorf("friend's playlists = %v, want A playlist with the owner's movies", got)
	}
}
