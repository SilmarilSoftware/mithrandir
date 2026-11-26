package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
)

func titles(body map[string]any) []string {
	items, _ := body["items"].([]any)
	out := make([]string, 0, len(items))
	for _, it := range items {
		it, _ := it.(map[string]any)
		title, _ := it["title"].(string)
		out = append(out, title)
	}
	return out
}

func TestBrowseLibraries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	s := e.signInWithPlex(t, "plex-a")
	if status, body := e.connect(t, s, ownedServer); status != http.StatusOK {
		t.Fatalf("connect = %d %v", status, body)
	}
	get := func(path string) (int, map[string]any) {
		resp, body := e.do(t, req{method: "GET", path: path, token: s.Token})
		return resp.StatusCode, body
	}

	// Before the first sync runs there are no libraries, only the queued sync.
	status, body := get("/api/v1/libraries")
	libs, _ := body["libraries"].([]any)
	syncs, _ := body["syncs"].([]any)
	if status != http.StatusOK || len(libs) != 0 || len(syncs) != 1 {
		t.Fatalf("GET libraries before sync = %d %v, want no libraries and one sync", status, body)
	}
	if job, _ := syncs[0].(map[string]any)["job"].(map[string]any); job["status"] != "queued" {
		t.Errorf("sync job = %v, want queued", job)
	}

	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Events: e.events})
	runner.Register(catalog.SyncJobType, e.catalog.Sync)
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	_, body = get("/api/v1/libraries")
	libs, _ = body["libraries"].([]any)
	syncs, _ = body["syncs"].([]any)
	if len(libs) != 1 || len(syncs) != 0 {
		t.Fatalf("GET libraries after sync = %v, want one library and no syncs", body)
	}
	lib, _ := libs[0].(map[string]any)
	if lib["title"] != "Movies" || lib["serverName"] != "Demo Plex Server" || lib["itemCount"] != 20.0 ||
		lib["syncState"] != "synced" || lib["syncedAt"] == nil {
		t.Errorf("library = %v, want Movies on Demo Plex Server, 20 items, synced", lib)
	}
	libID, _ := lib["id"].(string)
	items := "/api/v1/libraries/" + libID + "/items"

	tests := []struct {
		query string
		total float64
		want  []string
	}{
		{"?limit=3", 20, []string{"Battleship Potemkin", "Charade", "Detour"}},
		{"?limit=3&offset=18", 20, []string{"The Passion of Joan of Arc", "The Phantom of the Opera"}},
		{"?q=DR.", 2, []string{"Dr. Mabuse the Gambler", "The Cabinet of Dr. Caligari"}},
		{"?q=nothing+like+this", 0, []string{}},
		{"?decade=1940", 2, []string{"Detour", "His Girl Friday"}},
		{"?genre=science+fiction", 2, []string{"Metropolis", "Plan 9 from Outer Space"}},
		{"?collection=in", 0, []string{}},
		{"?collection=none&decade=1960&genre=horror", 2, []string{"Night of the Living Dead", "The Little Shop of Horrors"}},
	}
	for _, tt := range tests {
		status, body := get(items + tt.query)
		if got := titles(body); status != http.StatusOK || body["total"] != tt.total || !slices.Equal(got, tt.want) {
			t.Errorf("GET items%s = %d total %v %v, want total %v %v", tt.query, status, body["total"], got, tt.total, tt.want)
		}
	}
	for _, bad := range []string{"?limit=500", "?collection=some", "?decade=1925"} {
		if status, _ := get(items + bad); status != http.StatusUnprocessableEntity {
			t.Errorf("GET items%s = %d, want 422", bad, status)
		}
	}
	_, body = get(items + "?q=sherlock")
	if first, _ := body["items"].([]any); len(first) != 1 ||
		!slices.Equal(first[0].(map[string]any)["directors"].([]any), []any{"Buster Keaton"}) ||
		first[0].(map[string]any)["inProposal"] != false {
		t.Errorf("search sherlock = %v, want Sherlock Jr. by Buster Keaton in no proposal", body)
	}
	_, body = get(items + "?genre=nothing")
	filters, _ := body["filters"].(map[string]any)
	if decades, _ := filters["decades"].([]any); !slices.Equal(decades, []any{1920.0, 1940.0, 1950.0, 1960.0}) {
		t.Errorf("filters.decades = %v, want the decades present, whatever the filter", filters)
	}
	if genres, _ := filters["genres"].([]any); len(genres) == 0 || genres[0] != "Comedy" {
		t.Errorf("filters.genres = %v, want Comedy first, the most common", filters)
	}

	_, body = get(items + "?q=nosferatu")
	first, _ := body["items"].([]any)
	if len(first) != 1 {
		t.Fatalf("search nosferatu = %v", body)
	}
	itemID, _ := first[0].(map[string]any)["id"].(string)
	status, item := get(items + "/" + itemID)
	directors, _ := item["directors"].([]any)
	if status != http.StatusOK || item["title"] != "Nosferatu" || item["year"] != 1922.0 ||
		len(directors) != 1 || directors[0] != "F. W. Murnau" || item["libraryId"] != libID {
		t.Errorf("GET item = %d %v, want Nosferatu (1922) by F. W. Murnau", status, item)
	}
	if proposals, ok := item["proposals"].([]any); !ok || len(proposals) != 0 {
		t.Errorf("GET item proposals = %v, want an empty list", item["proposals"])
	}
	if status, _ := get(items + "/no-such-item"); status != http.StatusNotFound {
		t.Errorf("GET unknown item = %d, want 404", status)
	}

	// Another user sees none of it: foreign library and item IDs are 404.
	other := e.signInWithPlex(t, "plex-b")
	for _, path := range []string{items, items + "/" + itemID} {
		if got := e.status(t, req{method: "GET", path: path, token: other.Token}); got != http.StatusNotFound {
			t.Errorf("another user GET %s = %d, want 404", path, got)
		}
	}
	resp, body := e.do(t, req{method: "GET", path: "/api/v1/libraries", token: other.Token})
	if libs, _ := body["libraries"].([]any); resp.StatusCode != http.StatusOK || len(libs) != 0 {
		t.Errorf("another user GET libraries = %d %v, want none", resp.StatusCode, body)
	}

	// Item routes check access to the library's server like any other
	// server route: a refused Plex token signs the user out.
	e.advance(connections.EntitlementTTL)
	e.plex.Fail("GET /api/v2/resources", fakeplex.Unauthorized)
	resp, _ = e.do(t, req{method: "GET", path: items, token: s.Token})
	e.wantSignedOut(t, resp, s)
}
