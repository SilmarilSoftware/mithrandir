package fakeplex

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

type sectionsJSON struct {
	MediaContainer struct {
		Directory []struct{ Key, Title, Type string }
	}
}

type titlesJSON struct {
	MediaContainer struct {
		Metadata []struct{ RatingKey, Title string }
	}
}

func TestCreateAndScanSection(t *testing.T) {
	fx, err := LoadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	fx.Media = map[string][]Movie{"/media/Films": {{Title: "The General", Year: 1926}, {Title: "The Kid", Year: 1921}}}
	srv := httptest.NewServer(New(fx, Options{ScanDelay: 1}))
	t.Cleanup(srv.Close)
	owner := fx.Server.AccessToken
	create := func(q url.Values, token string, want int) {
		t.Helper()
		getJSON(t, http.MethodPost, srv.URL+"/library/sections?"+q.Encode(), token, want, nil)
	}
	films := url.Values{"name": {"Films"}, "type": {"movie"}, "agent": {"tv.plex.agents.movie"},
		"scanner": {"Plex Movie"}, "language": {"en-US"}, "location": {"/media/Films"}}
	bad := url.Values{}
	for k, v := range films {
		bad[k] = v
	}
	bad.Set("agent", "tv.plex.agents.series")
	create(bad, owner, http.StatusBadRequest)
	create(films, fx.Members[0].ServerToken, http.StatusForbidden)
	create(films, owner, http.StatusOK)
	create(films, owner, http.StatusBadRequest) // already there

	var secs sectionsJSON
	getJSON(t, http.MethodGet, srv.URL+"/library/sections", owner, http.StatusOK, &secs)
	key := ""
	for _, d := range secs.MediaContainer.Directory {
		if d.Title == "Films" && d.Type == "movie" {
			key = d.Key
		}
	}
	if key == "" {
		t.Fatalf("sections = %+v, want Films", secs)
	}
	all := srv.URL + "/library/sections/" + key + "/all"
	getJSON(t, http.MethodGet, srv.URL+"/library/sections/"+key+"/refresh", fx.Members[0].ServerToken, http.StatusForbidden, nil)
	getJSON(t, http.MethodGet, srv.URL+"/library/sections/"+key+"/refresh", owner, http.StatusOK, nil)
	var got titlesJSON
	getJSON(t, http.MethodGet, all, owner, http.StatusOK, &got)
	if n := len(got.MediaContainer.Metadata); n != 2 {
		t.Fatalf("after the scan delay: %d items, want 2", n)
	}
	// A second scan finds nothing new and adds nothing.
	getJSON(t, http.MethodGet, srv.URL+"/library/sections/"+key+"/refresh", owner, http.StatusOK, nil)
	got = titlesJSON{}
	getJSON(t, http.MethodGet, all, owner, http.StatusOK, &got)
	if n := len(got.MediaContainer.Metadata); n != 2 || got.MediaContainer.Metadata[0].RatingKey == "" {
		t.Errorf("after a second scan = %+v, want the same 2 items", got)
	}
}
