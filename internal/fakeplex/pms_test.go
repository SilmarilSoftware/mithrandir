package fakeplex

import (
	"net/http"
	"net/http/httptest"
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
