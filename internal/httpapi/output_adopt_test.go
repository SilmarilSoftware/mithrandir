package httpapi

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

// withOtherSections is the small fixture plus a TV section holding item 900
// and a music section, which Mithrandir does not read, holding item 901, so
// a playlist can mix in something that is not a film of the movie library.
func withOtherSections(t *testing.T) fakeplex.Fixture {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	fx.Sections = append(slices.Clone(fx.Sections),
		fakeplex.Section{Key: "2", Title: "TV Shows", Type: "show", Movies: []fakeplex.Movie{
			{RatingKey: "900", GUID: "plex://show/fake-900", Title: "Pilot", Year: 2001},
		}},
		fakeplex.Section{Key: "4", Title: "Music", Type: "artist", Movies: []fakeplex.Movie{
			{RatingKey: "901", GUID: "plex://track/fake-901", Title: "Overture", Year: 2001},
		}},
	)
	return fx
}

// adoptableKinds returns "kind title (count)" for each adoptable entry.
func adoptableKinds(body map[string]any) []string {
	out := []string{}
	list, _ := body["adoptable"].([]any)
	for _, a := range list {
		a, _ := a.(map[string]any)
		out = append(out, a["kind"].(string)+" "+a["title"].(string))
	}
	return out
}

func TestAdoptAnExistingCollection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	keys := ratingKeys(t, r, r.items[0], r.items[1], r.items[2])

	// Made in Plex, outside Mithrandir.
	col, err := e.plexWriter(t, r).CreateCollection(ctx, "1", "movie", "Made in Plex", keys[:2])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.plexAs(t, r).CreatePlaylist(ctx, "Owner picks", keys[1:3]); err != nil {
		t.Fatal(err)
	}
	e.resyncLater(t, r)

	listPath := "/api/v1/libraries/" + r.libraryID + "/outputs/adoptable"
	status, body := e.review(t, r.s, "GET", listPath, nil)
	if got := adoptableKinds(body); status != http.StatusOK || !slices.Equal(got, []string{"collection Made in Plex", "playlist Owner picks"}) {
		t.Fatalf("GET adoptable = %d %v", status, got)
	}
	first := body["adoptable"].([]any)[0].(map[string]any)
	if first["ratingKey"] != col.RatingKey || first["itemCount"] != float64(2) || len(first["posters"].([]any)) != 2 {
		t.Errorf("adoptable collection = %v", first)
	}

	adoptPath := "/api/v1/libraries/" + r.libraryID + "/outputs"
	adopt := map[string]any{"kind": "collection", "ratingKey": col.RatingKey}
	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "GET", listPath, nil); status != http.StatusNotFound {
		t.Errorf("another user GET adoptable = %d, want 404", status)
	}
	if status, _ := e.review(t, other, "POST", adoptPath, adopt); status != http.StatusNotFound {
		t.Errorf("another user POST adopt = %d, want 404", status)
	}

	before := len(e.plex.Writes())
	status, body = e.review(t, r.s, "POST", adoptPath, adopt)
	if status != http.StatusCreated || body["kind"] != "collection" || body["title"] != "Made in Plex" ||
		body["itemCount"] != float64(2) || body["lastSyncedAt"] != nil {
		t.Fatalf("POST adopt = %d %v", status, body)
	}
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("adopting wrote to Plex: %v", got)
	}
	id := body["id"].(string)
	if status, _ := e.review(t, r.s, "POST", adoptPath, adopt); status != http.StatusNotFound {
		t.Errorf("adopting it again = %d, want 404", status)
	}
	if _, body := e.review(t, r.s, "GET", listPath, nil); !slices.Equal(adoptableKinds(body), []string{"playlist Owner picks"}) {
		t.Errorf("after adopting, adoptable = %v", adoptableKinds(body))
	}
	_, detail := e.review(t, r.s, "GET", "/api/v1/outputs/"+id, nil)
	if drift := detail["drift"].(map[string]any); drift["status"] != "in_sync" || detail["proposalId"] != nil {
		t.Errorf("adopted output detail = %v", detail)
	}

	// From here it is managed like any other: a re-sync undoes a change made
	// in Plex, and delete removes it.
	if err := e.plexWriter(t, r).AddToCollection(ctx, col.RatingKey, keys[2:3]); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.review(t, r.s, "POST", "/api/v1/outputs/"+id+"/resync", nil); status != http.StatusAccepted {
		t.Fatalf("POST resync = %d", status)
	}
	e.drainResyncs(t)
	if got, want := collectionKeys(t, e, r, col.RatingKey), slices.Sorted(slices.Values(keys[:2])); !slices.Equal(got, want) {
		t.Errorf("after re-sync Plex holds %v, want %v", got, want)
	}
	if status, _ := e.review(t, r.s, "DELETE", "/api/v1/outputs/"+id, nil); status != http.StatusAccepted {
		t.Fatalf("DELETE = %d", status)
	}
	e.drainDeletes(t)
	if _, err := e.plexAs(t, r).CollectionItems(ctx, col.RatingKey); err == nil {
		t.Error("the adopted collection is still in Plex after delete")
	}
}

func TestSharedUserAdoptsOnlyTheirOwnPlaylists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnvWith(t, testOrigin, withOtherSections(t))
	owner := e.newReviewer(t, "plex-a", fakeAccountToken)
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	keys := ratingKeys(t, owner, owner.items[0], owner.items[1])

	col, err := e.plexWriter(t, owner).CreateCollection(ctx, "1", "movie", "Owner's collection", keys)
	if err != nil {
		t.Fatal(err)
	}
	ownerPL, err := e.plexAs(t, owner).CreatePlaylist(ctx, "Owner picks", keys[:1])
	if err != nil {
		t.Fatal(err)
	}
	fp := e.plexAs(t, friend)
	mine, err := fp.CreatePlaylist(ctx, "Friend picks", keys)
	if err != nil {
		t.Fatal(err)
	}
	// A playlist of a film and a show is in two libraries, so in neither to
	// adopt; one with a track is in the film library alone, but holds an
	// item that is not in it.
	twoLibraries, err := fp.CreatePlaylist(ctx, "With a show", []string{keys[0], "900"})
	if err != nil {
		t.Fatal(err)
	}
	mixed, err := fp.CreatePlaylist(ctx, "With a track", []string{keys[0], "901"})
	if err != nil {
		t.Fatal(err)
	}
	e.resyncLater(t, owner)
	e.resync(t, friend)

	adoptPath := "/api/v1/libraries/" + friend.libraryID + "/outputs"
	status, body := e.review(t, friend.s, "GET", adoptPath+"/adoptable", nil)
	if got := adoptableKinds(body); status != http.StatusOK || !slices.Equal(got, []string{"playlist Friend picks", "playlist With a track"}) {
		t.Fatalf("friend GET adoptable = %d %v", status, got)
	}
	cases := []struct {
		name      string
		kind, key string
		want      int
	}{
		{"the owner's collection", "collection", col.RatingKey, http.StatusConflict},
		{"the owner's playlist", "playlist", ownerPL.RatingKey, http.StatusNotFound},
		{"a playlist in two libraries", "playlist", twoLibraries.RatingKey, http.StatusNotFound},
		{"a playlist holding a track", "playlist", mixed.RatingKey, http.StatusUnprocessableEntity},
		{"a key that is not in the library", "playlist", "424242", http.StatusNotFound},
	}
	for _, c := range cases {
		if status, body := e.review(t, friend.s, "POST", adoptPath, map[string]any{"kind": c.kind, "ratingKey": c.key}); status != c.want {
			t.Errorf("friend adopts %s = %d %v, want %d", c.name, status, body, c.want)
		}
	}
	if outs, _ := friend.tn.ManagedOutputs(ctx); len(outs) != 0 {
		t.Errorf("refused adoptions recorded %+v", outs)
	}

	status, body = e.review(t, friend.s, "POST", adoptPath, map[string]any{"kind": "playlist", "ratingKey": mine.RatingKey})
	if status != http.StatusCreated || body["kind"] != "playlist" || body["itemCount"] != float64(2) {
		t.Fatalf("friend adopts their playlist = %d %v", status, body)
	}

	// The owner never sees the friend's playlists.
	_, body = e.review(t, owner.s, "GET", "/api/v1/libraries/"+owner.libraryID+"/outputs/adoptable", nil)
	if got := adoptableKinds(body); !slices.Equal(got, []string{"collection Owner's collection", "playlist Owner picks"}) {
		t.Errorf("owner adoptable = %v", got)
	}
	if status, _ := e.review(t, owner.s, "POST", "/api/v1/libraries/"+owner.libraryID+"/outputs",
		map[string]any{"kind": "playlist", "ratingKey": mixed.RatingKey}); status != http.StatusNotFound {
		t.Errorf("owner adopts the friend's playlist = %d, want 404", status)
	}
}

// Adopting reads the collection or playlist in Plex first: one Plex cannot
// read now is a 502 to try again, and one gone from Plex since the last
// sync is no longer there to adopt.
func TestAdoptNeedsToReadItInPlex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	keys := ratingKeys(t, r, r.items[0], r.items[1])
	col, err := e.plexWriter(t, r).CreateCollection(ctx, "1", "movie", "Made in Plex", keys)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := e.plexAs(t, r).CreatePlaylist(ctx, "Owner picks", keys)
	if err != nil {
		t.Fatal(err)
	}
	e.resyncLater(t, r)
	adoptPath := "/api/v1/libraries/" + r.libraryID + "/outputs"
	collection := map[string]any{"kind": "collection", "ratingKey": col.RatingKey}
	playlist := map[string]any{"kind": "playlist", "ratingKey": pl.RatingKey}

	e.plex.Fail("GET /library/collections/{id}/children", fakeplex.Unavailable)
	e.plex.Fail("GET /playlists/{id}/items", fakeplex.Unavailable)
	for _, body := range []map[string]any{collection, playlist} {
		if status, got := e.review(t, r.s, "POST", adoptPath, body); status != http.StatusBadGateway {
			t.Errorf("adopt %s while Plex cannot read it = %d %v, want 502", body["kind"], status, got)
		}
	}
	e.plex.Fail("GET /library/collections/{id}/children", fakeplex.None)
	e.plex.Fail("GET /playlists/{id}/items", fakeplex.None)

	if err := e.plexWriter(t, r).DeleteCollection(ctx, col.RatingKey); err != nil {
		t.Fatal(err)
	}
	if status, got := e.review(t, r.s, "POST", adoptPath, collection); status != http.StatusNotFound {
		t.Errorf("adopt a collection gone from Plex = %d %v, want 404", status, got)
	}
}
