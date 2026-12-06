package fakeplex

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestMoviePaging(t *testing.T) {
	fx, err := LoadFile("../../testdata/fakeplex/library.json")
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	srv := httptest.NewServer(New(fx, Options{}))
	t.Cleanup(srv.Close)
	total := len(fx.Sections[0].Movies)

	type page struct {
		MediaContainer struct {
			Size, TotalSize, Offset int
			Metadata                []metadataJSON
		}
	}
	tests := []struct {
		name                 string
		query                string
		wantOffset, wantSize int
		wantGUIDs            bool
	}{
		{"everything without paging", "", 0, total, false},
		{"first page with GUIDs", "?includeGuids=1&X-Plex-Container-Start=0&X-Plex-Container-Size=50", 0, 50, true},
		{"short last page", "?X-Plex-Container-Start=120&X-Plex-Container-Size=50", 120, total - 120, false},
		{"start past the end", "?X-Plex-Container-Start=999&X-Plex-Container-Size=50", total, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var p page
			getJSON(t, http.MethodGet, srv.URL+"/library/sections/1/all"+tt.query, "fake-server-token", http.StatusOK, &p)
			mc := p.MediaContainer
			if mc.Offset != tt.wantOffset || mc.Size != tt.wantSize || len(mc.Metadata) != tt.wantSize || mc.TotalSize != total {
				t.Fatalf("container = offset %d size %d len %d total %d", mc.Offset, mc.Size, len(mc.Metadata), mc.TotalSize)
			}
			if tt.wantSize > 0 && (len(mc.Metadata[0].Guids) > 0) != tt.wantGUIDs {
				t.Errorf("GUIDs present = %v, want %v", len(mc.Metadata[0].Guids) > 0, tt.wantGUIDs)
			}
		})
	}

	t.Run("paging headers", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/library/sections/1/all", nil)
		req.Header.Set("X-Plex-Token", "fake-server-token")
		req.Header.Set("X-Plex-Container-Start", "10")
		req.Header.Set("X-Plex-Container-Size", "5")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("status %d", resp.StatusCode)
		}
	})

	for _, path := range []string{"/library/sections/1/all", "/library/sections/1/collections", "/library/metadata/2000", "/library/collections/9001/children"} {
		getJSON(t, http.MethodGet, srv.URL+path, "fake-account-token", http.StatusUnauthorized, nil)
	}
	for _, path := range []string{"/library/sections/9/all", "/library/sections/9/collections", "/library/metadata/1", "/library/collections/1/children"} {
		getJSON(t, http.MethodGet, srv.URL+path, "fake-server-token", http.StatusNotFound, nil)
	}
}

func TestEndPagingEarly(t *testing.T) {
	fx, err := LoadFile("../../testdata/fakeplex/library.json")
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	f := New(fx, Options{})
	f.Fail("GET /library/sections/{key}/all", EndPagingEarly)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	total := len(fx.Sections[0].Movies)

	var p struct {
		MediaContainer struct{ Size, TotalSize, Offset int }
	}
	tests := []struct {
		query    string
		wantSize int
	}{
		{"?X-Plex-Container-Start=0&X-Plex-Container-Size=40", 40},
		{"?X-Plex-Container-Start=40&X-Plex-Container-Size=40", 0},
	}
	for _, tt := range tests {
		getJSON(t, http.MethodGet, srv.URL+"/library/sections/1/all"+tt.query, "fake-server-token", http.StatusOK, &p)
		if mc := p.MediaContainer; mc.Size != tt.wantSize || mc.TotalSize != total {
			t.Errorf("%s: size %d total %d, want size %d total %d", tt.query, mc.Size, mc.TotalSize, tt.wantSize, total)
		}
	}
}

// A member whose share is restricted by label never gets a labelled film
// from the server: not in a listing or its total, by its key, or as a
// collection's child. The owner still gets them all.
func TestRestrictedMemberSeesNoHiddenFilms(t *testing.T) {
	fx, err := LoadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	sec := &fx.Sections[0]
	hidden, shown := sec.Movies[1], sec.Movies[0]
	sec.Movies[1].Labels = []string{"Grown-ups"}
	sec.Collections = []Collection{{RatingKey: "900", Title: "Silents", Items: []string{shown.RatingKey, hidden.RatingKey}}}
	fx.Members[0].HiddenLabels = []string{"Grown-ups"}
	srv := httptest.NewServer(New(fx, Options{}))
	t.Cleanup(srv.Close)
	owner, member := fx.Server.AccessToken, fx.Members[0].ServerToken

	type listJSON struct {
		MediaContainer struct {
			TotalSize int
			Metadata  []struct{ RatingKey string }
		}
	}
	keys := func(token, path string) (total int, keys []string) {
		t.Helper()
		var got listJSON
		getJSON(t, http.MethodGet, srv.URL+path, token, http.StatusOK, &got)
		for _, m := range got.MediaContainer.Metadata {
			keys = append(keys, m.RatingKey)
		}
		return got.MediaContainer.TotalSize, keys
	}
	all := "/library/sections/" + sec.Key + "/all"
	if total, got := keys(owner, all); total != len(sec.Movies) || !slices.Contains(got, hidden.RatingKey) {
		t.Errorf("the owner's listing has %d films %v, want all %d with %s", total, got, len(sec.Movies), hidden.RatingKey)
	}
	total, got := keys(member, all)
	if total != len(sec.Movies)-1 || len(got) != total || slices.Contains(got, hidden.RatingKey) || !slices.Contains(got, shown.RatingKey) {
		t.Errorf("the member's listing has %d films %v, want all but %s", total, got, hidden.RatingKey)
	}
	// Paging counts only what the member sees.
	if _, got := keys(member, all+"?X-Plex-Container-Start=1&X-Plex-Container-Size=1"); len(got) != 1 || got[0] != sec.Movies[2].RatingKey {
		t.Errorf("the member's second film = %v, want %s", got, sec.Movies[2].RatingKey)
	}
	getJSON(t, http.MethodGet, srv.URL+"/library/metadata/"+hidden.RatingKey, owner, http.StatusOK, nil)
	getJSON(t, http.MethodGet, srv.URL+"/library/metadata/"+hidden.RatingKey, member, http.StatusNotFound, nil)
	getJSON(t, http.MethodGet, srv.URL+"/library/metadata/"+shown.RatingKey, member, http.StatusOK, nil)
	children := "/library/collections/900/children"
	if _, got := keys(owner, children); len(got) != 2 {
		t.Errorf("the owner's collection has %v, want both films", got)
	}
	if _, got := keys(member, children); !slices.Equal(got, []string{shown.RatingKey}) {
		t.Errorf("the member's collection has %v, want only %s", got, shown.RatingKey)
	}
}
