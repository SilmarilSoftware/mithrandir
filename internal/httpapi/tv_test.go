package httpapi

import (
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

// tvFixture is the small fixture with a TV section of three shows in place
// of its movie section.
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
	}}}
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
