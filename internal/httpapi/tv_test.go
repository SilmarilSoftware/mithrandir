package httpapi

import (
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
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
// shows, and chat is not offered there yet.
func TestATVLibraryAppliesACollectionOfShowsAndHasNoChat(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, tvFixture(t))
	e.catalog.Shows = true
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
	if status, body := e.review(t, r.s, "POST", path, map[string]any{"title": "Shows"}); status != http.StatusUnprocessableEntity {
		t.Errorf("POST conversation in a TV library = %d %v; want 422", status, body)
	}
}

// A TV library's shows carry their season counts when browsed and their
// media type, seasons and episodes on their own page.
func TestATVLibrarysShowsCarryTheirSeasons(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, tvFixture(t))
	e.catalog.Shows = true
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
	e.catalog.Shows = true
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
