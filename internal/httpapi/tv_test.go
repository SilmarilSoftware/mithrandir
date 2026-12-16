package httpapi

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// tvFixture is the small fixture with a TV section of three shows, and a
// Plex collection of two of them, in place of its movie section.
func tvFixture(t *testing.T) fakeplex.Fixture {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	show := func(key, title string, year int) fakeplex.Show {
		return fakeplex.Show{RatingKey: key, GUID: "plex://show/fake-" + key, Title: title, Year: year, Studio: "Fixture Network", SeasonCount: 2, EpisodeCount: 20}
	}
	fx.Sections = []fakeplex.Section{{Key: "1", Title: "TV Shows", Type: "show", Shows: []fakeplex.Show{
		show("3000", "Harbor Patrol", 1990), show("3010", "Harbor Patrol: Night Shift", 1996), show("3020", "The Quiet Valley", 2005),
	}, Collections: []fakeplex.Collection{{RatingKey: "9100", Title: "Harbor Patrol Shows", Items: []string{"3000", "3010"}}}}}
	return fx
}

// A collection proposal in a TV library is applied as a collection of
// shows, and chat starts there as in a film library, from a show too.
func TestATVLibraryAppliesACollectionOfShowsAndHasChat(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, tvFixture(t))
	r := e.newReviewer(t, "plex-a", fakeAccountToken)

	o := e.applyCollection(t, r)
	writes := e.plex.Writes()
	if len(writes) != 1 || writes[0].Route != createRoute || writes[0].Query.Get("type") != "2" || writes[0].Query.Get("sectionId") != "1" {
		t.Fatalf("Plex writes = %+v; want one create of a collection of shows", writes)
	}
	if o.Kind != "collection" || o.LibraryID != r.libraryID || o.RatingKey == "" {
		t.Errorf("managed output = %+v", o)
	}

	path := "/api/v1/libraries/" + r.libraryID + "/conversations"
	if status, body := e.review(t, r.s, "POST", path, map[string]any{"title": "Shows"}); status != http.StatusCreated {
		t.Errorf("POST conversation in a TV library = %d %v; want 201", status, body)
	}
	if status, body := e.review(t, r.s, "POST", path, map[string]any{"seedItemId": r.items[0]}); status != http.StatusCreated || body["seedItemId"] != r.items[0] {
		t.Errorf("POST conversation about a show = %d %v; want 201 seeded with it", status, body)
	}
}

// A TV library's shows carry their season counts when browsed and their
// media type, seasons and episodes on their own page.
func TestATVLibrarysShowsCarryTheirSeasons(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, tvFixture(t))
	r := e.newReviewer(t, "plex-a", fakeAccountToken)

	status, page := e.review(t, r.s, "GET", "/api/v1/libraries/"+r.libraryID+"/items", nil)
	items, _ := page["items"].([]any)
	if status != http.StatusOK || len(items) != 3 {
		t.Fatalf("GET items = %d %v; want three shows", status, page)
	}
	first, _ := items[0].(map[string]any)
	if first["title"] != "Harbor Patrol" || first["seasons"] != float64(2) {
		t.Errorf("first browsed show = %v; want Harbor Patrol with 2 seasons", first)
	}

	id, _ := first["id"].(string)
	status, item := e.review(t, r.s, "GET", "/api/v1/libraries/"+r.libraryID+"/items/"+id, nil)
	if status != http.StatusOK || item["mediaType"] != "show" || item["seasons"] != float64(2) || item["episodes"] != float64(20) {
		t.Errorf("GET item = %d %v; want a show with 2 seasons and 20 episodes", status, item)
	}
}

// Every proposal and collection names its library's media type, so the
// pages that show one can speak of shows.
func TestATVLibrarysProposalsAndCollectionsSayTheyHoldShows(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, tvFixture(t))
	r := e.newReviewer(t, "plex-a", fakeAccountToken)

	status, list := e.review(t, r.s, "GET", "/api/v1/proposals", nil)
	rows, _ := list["proposals"].([]any)
	if status != http.StatusOK || len(rows) == 0 {
		t.Fatalf("GET proposals = %d %v", status, list)
	}
	for _, row := range rows {
		if row, _ := row.(map[string]any); row["mediaType"] != "show" {
			t.Errorf("proposal row %v; want mediaType show", row)
		}
	}
	if status, p := e.review(t, r.s, "GET", "/api/v1/proposals/"+r.collection, nil); status != http.StatusOK || p["mediaType"] != "show" {
		t.Errorf("GET proposal = %d %v; want mediaType show", status, p)
	}

	status, adoptable := e.review(t, r.s, "GET", "/api/v1/outputs/adoptable", nil)
	arows, _ := adoptable["adoptable"].([]any)
	if status != http.StatusOK || len(arows) != 1 {
		t.Fatalf("GET adoptable = %d %v; want the Plex collection of shows", status, adoptable)
	}
	if first, _ := arows[0].(map[string]any); first["mediaType"] != "show" {
		t.Errorf("adoptable row %v; want mediaType show", first)
	}

	o := e.applyCollection(t, r)
	status, outs := e.review(t, r.s, "GET", "/api/v1/outputs", nil)
	orows, _ := outs["outputs"].([]any)
	if status != http.StatusOK || len(orows) != 1 {
		t.Fatalf("GET outputs = %d %v; want one collection", status, outs)
	}
	if first, _ := orows[0].(map[string]any); first["mediaType"] != "show" {
		t.Errorf("output row %v; want mediaType show", first)
	}
	if status, out := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); status != http.StatusOK || out["mediaType"] != "show" {
		t.Errorf("GET output = %d %v; want mediaType show", status, out)
	}
}

// A playlist proposal in a TV library makes a Plex playlist of every
// episode of its shows. The next sync finds it in step with what was
// recorded, an update that drops a show takes out every episode of it, and
// Sync from Plex records each show once.
func TestATVPlaylistPlaysEveryEpisodeOfItsShows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnvWith(t, testOrigin, tvFixture(t))
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	keys := ratingKeys(t, r, r.items[:2]...)
	episodesOf := func(title string) map[string]int {
		t.Helper()
		n := map[string]int{}
		for _, k := range e.playlistsOf(t, r)[title] {
			n[k]++
		}
		return n
	}

	status, body := e.review(t, r.s, "POST", "/api/v1/proposals/"+r.playlist+"/add-to-plex", nil)
	if status != http.StatusAccepted {
		t.Fatalf("add a playlist of shows = %d %v", status, body)
	}
	e.drainApplies(t)
	if run := e.applyJob(t, r, body); run.Status != store.JobSucceeded {
		t.Fatalf("apply job = %s %q, want succeeded", run.Status, run.Error)
	}
	if got := episodesOf("A playlist"); len(got) != 2 || got[keys[0]] != 20 || got[keys[1]] != 20 {
		t.Fatalf("Plex playlist plays %v; want the 20 episodes of each of %v", got, keys)
	}
	outs, err := r.tn.ManagedOutputs(ctx)
	if err != nil || len(outs) != 1 || outs[0].Kind != "playlist" {
		t.Fatalf("ManagedOutputs = %+v, %v; want the playlist", outs, err)
	}
	path := "/api/v1/outputs/" + outs[0].ID

	e.syncThenAfterSync(t, r)
	if _, body := e.review(t, r.s, "GET", path, nil); body["drift"].(map[string]any)["status"] != "in_sync" {
		t.Errorf("drift after a sync = %v, want in_sync", body["drift"])
	}

	if status, body := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": r.items[1:2]}); status != http.StatusAccepted {
		t.Fatalf("PUT items = %d %v", status, body)
	}
	e.drainUpdates(t)
	if run := e.updateJob(t, r, outs[0].ID); run.Status != store.JobSucceeded {
		t.Fatalf("update job = %+v", run)
	}
	if got := episodesOf("A playlist"); len(got) != 1 || got[keys[1]] != 20 {
		t.Errorf("Plex playlist after dropping a show plays %v; want only the 20 episodes of %s", got, keys[1])
	}

	if status, _ := e.review(t, r.s, "POST", path+"/pull", nil); status != http.StatusAccepted {
		t.Fatal("POST pull")
	}
	e.drainPulls(t)
	if _, body := e.review(t, r.s, "GET", path, nil); !slices.Equal(idsOf(body["items"]), r.items[1:2]) {
		t.Errorf("recorded items after Sync from Plex = %v, want the one show once", idsOf(body["items"]))
	}
}

// A playlist of shows holds an entry per episode, so a lost answer's
// reconcile still finds it by the shows its entries play.
func TestReconcileFindsAPlaylistOfShows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnvWith(t, testOrigin, tvFixture(t))
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.playlist
	if status, _ := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Fatal("approve")
	}
	restore := e.dropCreateAnswers()
	_, body := e.review(t, r.s, "POST", path+"/apply", nil)
	e.drainOutputs(t)
	restore()
	if run := e.applyJob(t, r, body); run.Status != store.JobFailed {
		t.Errorf("apply job = %s %q, want failed as uncertain", run.Status, run.Error)
	}
	if got := r.state(t, r.playlist); got != "applied" {
		t.Errorf("state = %s, want applied: the reconcile should find the playlist of 40 episodes", got)
	}
	if outs, err := r.tn.ManagedOutputs(ctx); err != nil || len(outs) != 1 || e.playlistCreates() != 1 {
		t.Errorf("ManagedOutputs = %v, %v after %d creates; want the one found playlist", outs, err, e.playlistCreates())
	}
}
