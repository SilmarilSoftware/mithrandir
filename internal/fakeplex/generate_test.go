package fakeplex

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestGenerate(t *testing.T) {
	opts := GenerateOptions{Movies: 600, Shows: 5, Seed: 7}
	fx := Generate(opts)
	if !reflect.DeepEqual(fx, Generate(opts)) {
		t.Fatal("the same options gave two different libraries")
	}
	if reflect.DeepEqual(fx, Generate(GenerateOptions{Movies: 600, Shows: 5, Seed: 8})) {
		t.Error("another seed gave the same library")
	}
	if len(fx.Sections) != 2 || fx.Sections[0].Type != "movie" || fx.Sections[1].Type != "show" {
		t.Fatalf("sections = %+v, want a movie and a show section", fx.Sections)
	}
	movies, shows := fx.Sections[0], fx.Sections[1]
	if len(movies.Movies) != 600 || len(shows.Shows) != 5 {
		t.Fatalf("%d movies and %d shows, want 600 and 5", len(movies.Movies), len(shows.Shows))
	}
	if len(movies.Collections) != 5 || len(fx.User.Playlists) != 10 {
		t.Errorf("%d collections and %d playlists, want 5 and 10", len(movies.Collections), len(fx.User.Playlists))
	}

	keys := map[string]bool{}
	unique := func(k string) {
		t.Helper()
		if k == "" || keys[k] {
			t.Fatalf("rating key %q is empty or repeated", k)
		}
		keys[k] = true
	}
	directors := map[string]int{}
	for _, m := range movies.Movies {
		unique(m.RatingKey)
		if m.Title == "" || m.Year < 1920 || m.Year > 2025 || len(m.Genres) == 0 || len(m.Cast) < 4 || m.Summary == "" || m.Studio == "" {
			t.Fatalf("movie %+v lacks something a real one has", m)
		}
		directors[m.Director]++
	}
	most := 0
	for _, n := range directors {
		most = max(most, n)
	}
	if most < 5 {
		t.Errorf("the busiest director made %d films; people should repeat as in a real library", most)
	}
	for _, sh := range shows.Shows {
		unique(sh.RatingKey)
		if len(sh.Seasons) == 0 {
			t.Fatalf("show %s has no seasons", sh.Title)
		}
		for i, se := range sh.Seasons {
			unique(se.RatingKey)
			if se.Index != i+1 || len(se.Episodes) < 6 {
				t.Fatalf("season %+v of %s is misnumbered or short", se.Index, sh.Title)
			}
			for _, ep := range se.Episodes {
				unique(ep.RatingKey)
			}
		}
	}
	for _, c := range movies.Collections {
		unique(c.RatingKey)
	}
}

func TestShowSection(t *testing.T) {
	fx := Generate(GenerateOptions{Movies: 10, Shows: 3, Seed: 1})
	srv := httptest.NewServer(New(fx, Options{}))
	t.Cleanup(srv.Close)
	shows := fx.Sections[1].Shows
	var seasons, episodes int
	for _, sh := range shows {
		seasons += len(sh.Seasons)
		for _, se := range sh.Seasons {
			episodes += len(se.Episodes)
		}
	}
	first := shows[0]
	firstEpisodes := 0
	for _, se := range first.Seasons {
		firstEpisodes += len(se.Episodes)
	}

	type page struct {
		MediaContainer struct {
			Size, TotalSize, Offset int
			Metadata                []metadataJSON
		}
	}
	tests := []struct {
		name, path        string
		wantTotal         int
		wantType, wantKey string
	}{
		{"shows", "/library/sections/2/all", len(shows), "show", first.RatingKey},
		{"seasons", "/library/sections/2/all?type=3", seasons, "season", first.Seasons[0].RatingKey},
		{"episodes", "/library/sections/2/all?type=4&includeGuids=1", episodes, "episode", first.Seasons[0].Episodes[0].RatingKey},
		{"a show's seasons", "/library/metadata/" + first.RatingKey + "/children", len(first.Seasons), "season", first.Seasons[0].RatingKey},
		{"a season's episodes", "/library/metadata/" + first.Seasons[0].RatingKey + "/children", len(first.Seasons[0].Episodes), "episode", first.Seasons[0].Episodes[0].RatingKey},
		{"a show's episodes", "/library/metadata/" + first.RatingKey + "/allLeaves", firstEpisodes, "episode", first.Seasons[0].Episodes[0].RatingKey},
		{"one episode", "/library/metadata/" + first.Seasons[0].Episodes[0].RatingKey, 0, "episode", first.Seasons[0].Episodes[0].RatingKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var p page
			getJSON(t, http.MethodGet, srv.URL+tt.path, "fake-server-token", http.StatusOK, &p)
			mc := p.MediaContainer
			if mc.TotalSize != tt.wantTotal || len(mc.Metadata) == 0 {
				t.Fatalf("total %d with %d items, want total %d", mc.TotalSize, len(mc.Metadata), tt.wantTotal)
			}
			md := mc.Metadata[0]
			if md.Type != tt.wantType || md.RatingKey != tt.wantKey || md.LibrarySectionID != 2 {
				t.Errorf("first item = %s %s in section %d, want %s %s in section 2", md.Type, md.RatingKey, md.LibrarySectionID, tt.wantType, tt.wantKey)
			}
			if md.Type == "episode" && (md.GrandparentTitle != first.Title || md.ParentIndex != 1 || md.Index != 1 || md.Duration == 0) {
				t.Errorf("episode %+v does not name its show, season and number", md)
			}
		})
	}

	t.Run("episodes page", func(t *testing.T) {
		var p page
		getJSON(t, http.MethodGet, srv.URL+"/library/sections/2/all?type=4&X-Plex-Container-Start=5&X-Plex-Container-Size=10", "fake-server-token", http.StatusOK, &p)
		if mc := p.MediaContainer; mc.Offset != 5 || mc.Size != 10 || mc.TotalSize != episodes {
			t.Errorf("page = offset %d size %d total %d", mc.Offset, mc.Size, mc.TotalSize)
		}
	})
	t.Run("unknown type", func(t *testing.T) {
		getJSON(t, http.MethodGet, srv.URL+"/library/sections/2/all?type=9", "fake-server-token", http.StatusBadRequest, nil)
	})
	t.Run("an episode has no children", func(t *testing.T) {
		getJSON(t, http.MethodGet, srv.URL+"/library/metadata/"+first.Seasons[0].Episodes[0].RatingKey+"/children", "fake-server-token", http.StatusNotFound, nil)
	})
	t.Run("needs a token", func(t *testing.T) {
		getJSON(t, http.MethodGet, srv.URL+"/library/metadata/"+first.RatingKey+"/allLeaves", "", http.StatusUnauthorized, nil)
	})
}

func TestMovieLookupAfterAdd(t *testing.T) {
	fx := Generate(GenerateOptions{Movies: 3, Seed: 1})
	f := New(fx, Options{})
	if _, ok := f.movie(fx.Sections[0].Movies[2].RatingKey); !ok {
		t.Fatal("a fixture movie is not found")
	}
	// The lookup built its index; adding a movie must not leave it stale.
	key, err := f.AddMovie("1", Movie{Title: "Added", GUID: "plex://movie/added"})
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := f.movie(key); !ok || m.Title != "Added" {
		t.Errorf("movie(%s) = %+v, %v; want the added movie", key, m, ok)
	}
}
