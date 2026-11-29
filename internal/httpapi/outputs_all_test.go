package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// recordOutput records a managed output in a library a minute later, as an
// apply would, from a new proposal of the given target, and returns its ID.
// It never calls Plex, so it can record a collection a user could not
// write, as if Plex reported them the owner when it was applied.
func (e *authEnv) recordOutput(t *testing.T, tn *store.Tenant, libraryID, target, title string, items []string) string {
	t.Helper()
	ctx := context.Background()
	e.advance(time.Minute)
	run, err := tn.CreateProposalRun(ctx, libraryID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	p, err := tn.CreateProposal(ctx, store.NewProposal{RunID: run.ID, Type: "series", Title: title, Target: target, ItemIDs: items})
	if err != nil {
		t.Fatal(err)
	}
	if err := tn.SetProposalState(ctx, p.ID, "staged", "applying"); err != nil {
		t.Fatal(err)
	}
	if err := tn.RecordApplyResult(ctx, p.ID, "rk-"+p.ID); err != nil {
		t.Fatal(err)
	}
	if err := tn.FinishApply(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	outs, err := tn.ManagedOutputs(ctx)
	if err != nil || len(outs) == 0 {
		t.Fatalf("ManagedOutputs = %v, %v", outs, err)
	}
	return outs[len(outs)-1].ID
}

// libraryItemIDs returns the IDs of a library's first n items.
func libraryItemIDs(t *testing.T, tn *store.Tenant, libraryID string, n int) []string {
	t.Helper()
	stored, err := tn.LibraryItems(context.Background(), libraryID)
	if err != nil || len(stored) < n {
		t.Fatalf("LibraryItems = %d, %v, want at least %d", len(stored), err, n)
	}
	out := []string{}
	for _, it := range stored[:n] {
		out = append(out, it.ID)
	}
	return out
}

// sharedLibrary connects the user to the server shared with them and records
// a library of three films on it, as a sync would; the fake shared server
// serves no library of its own.
func (e *authEnv) sharedLibrary(t *testing.T, r reviewer) store.Library {
	t.Helper()
	ctx := context.Background()
	status, body := e.connect(t, r.s, sharedServer)
	if status != http.StatusOK || body["role"] != "shared" {
		t.Fatalf("connect shared = %d %v", status, body)
	}
	lib, err := r.tn.SaveLibrary(ctx, body["id"].(string), "7", "Friend's Films", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	items := []store.CatalogItem{}
	for _, k := range []string{"7001", "7002", "7003"} {
		items = append(items, store.CatalogItem{RatingKey: k, MediaType: "movie", PlexGUID: "plex://movie/" + k, Title: "Borrowed " + k, Year: 2001})
	}
	if _, err := r.tn.SaveLibraryItems(ctx, lib.ID, "seed", items); err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestListOutputsAcrossLibraries(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	s, tn, libs := e.syncedUser(t, "plex-a", fakeAccountToken, store.RoleMember)
	ids := libraryIDsByTitle(libs)
	movies, shorts := ids["Movies"], ids["Shorts"]
	owner := reviewer{s: s, tn: tn}
	friends := e.sharedLibrary(t, owner)

	moviesCol := e.recordOutput(t, tn, movies, "collection", "Movies collection", libraryItemIDs(t, tn, movies, 3))
	shortsList := e.recordOutput(t, tn, shorts, "playlist", "Shorts playlist", libraryItemIDs(t, tn, shorts, 2))
	// Plex reports the friend's server as shared, so a collection there does
	// not exist for this user.
	e.recordOutput(t, tn, friends.ID, "collection", "Friend's collection", libraryItemIDs(t, tn, friends.ID, 2))
	friendsList := e.recordOutput(t, tn, friends.ID, "playlist", "Friend's playlist", libraryItemIDs(t, tn, friends.ID, 3))
	moviesList := e.recordOutput(t, tn, movies, "playlist", "Movies playlist", libraryItemIDs(t, tn, movies, 1))

	libOf := map[string]string{moviesCol: movies, shortsList: shorts, friendsList: friends.ID, moviesList: movies}
	titleOf := map[string]string{movies: "Movies", shorts: "Shorts", friends.ID: "Friend's Films"}
	serverOf := map[string]string{movies: ownedServer, shorts: ownedServer, friends.ID: sharedServer}

	tests := []struct {
		name, query string
		want        []string
	}{
		{"every library, newest first", "", []string{moviesList, friendsList, shortsList, moviesCol}},
		{"collections only", "?kind=collection", []string{moviesCol}},
		{"playlists only", "?kind=playlist", []string{moviesList, friendsList, shortsList}},
		{"one library", "?library=" + movies, []string{moviesList, moviesCol}},
		{"one library, one kind", "?library=" + movies + "&kind=playlist", []string{moviesList}},
		{"the shared library", "?library=" + friends.ID, []string{friendsList}},
		{"the shared library's collections", "?library=" + friends.ID + "&kind=collection", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := e.review(t, s, "GET", "/api/v1/outputs"+tt.query, nil)
			if got := outputIDs(body); status != http.StatusOK || !slices.Equal(got, tt.want) {
				t.Fatalf("GET outputs%s = %d %v, want %v", tt.query, status, got, tt.want)
			}
			for _, o := range body["outputs"].([]any) {
				o := o.(map[string]any)
				lib := libOf[o["id"].(string)]
				if o["libraryId"] != lib || o["libraryTitle"] != titleOf[lib] {
					t.Errorf("row %v library = %v %v, want %s %s", o["id"], o["libraryId"], o["libraryTitle"], lib, titleOf[lib])
				}
				if url, _ := o["plexUrl"].(string); !strings.Contains(url, "/server/"+serverOf[lib]+"/") {
					t.Errorf("row %v plexUrl = %v, want one on %s", o["id"], url, serverOf[lib])
				}
				if posters, _ := o["posters"].([]any); o["itemCount"] != float64(len(posters)) || len(posters) == 0 {
					t.Errorf("row %v = %v, want its films as posters", o["id"], o)
				}
			}
		})
	}

	t.Run("one library matches the library's own list", func(t *testing.T) {
		for _, lib := range []string{movies, shorts, friends.ID} {
			_, all := e.review(t, s, "GET", "/api/v1/outputs?library="+lib, nil)
			_, own := e.review(t, s, "GET", "/api/v1/libraries/"+lib+"/outputs", nil)
			if !slices.Equal(outputIDs(all), outputIDs(own)) {
				t.Errorf("library=%s = %v, library list = %v", lib, outputIDs(all), outputIDs(own))
			}
		}
	})

	t.Run("a library that is not the user's is not found", func(t *testing.T) {
		_, _, otherLibs := e.syncedUser(t, "plex-b", fakeAccountToken, store.RoleMember)
		for _, lib := range []string{otherLibs[0].ID, "no-such-library"} {
			if status, body := e.review(t, s, "GET", "/api/v1/outputs?library="+lib, nil); status != http.StatusNotFound {
				t.Errorf("GET outputs?library=%s = %d %v, want 404", lib, status, body)
			}
		}
	})

	t.Run("an unknown kind is refused", func(t *testing.T) {
		if status, _ := e.review(t, s, "GET", "/api/v1/outputs?kind=album", nil); status != http.StatusUnprocessableEntity {
			t.Errorf("GET outputs?kind=album = %d, want 422", status)
		}
	})

	t.Run("signed out", func(t *testing.T) {
		for _, path := range []string{"/api/v1/outputs", "/api/v1/outputs/adoptable"} {
			if resp, _ := e.do(t, req{method: "GET", path: path}); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("GET %s signed out = %d, want 401", path, resp.StatusCode)
			}
		}
	})
}

func TestListOutputsAcrossLibrariesForASharedUser(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	// Plex reports the server as shared with the friend.
	s, tn, libs := e.syncedUser(t, "plex-friend", "fake-friend-token", store.RoleMember)
	if len(libs) != 2 {
		t.Fatalf("Libraries = %v, want two", libs)
	}
	e.recordOutput(t, tn, libs[0].ID, "collection", "A collection", libraryItemIDs(t, tn, libs[0].ID, 2))
	first := e.recordOutput(t, tn, libs[0].ID, "playlist", "A playlist", libraryItemIDs(t, tn, libs[0].ID, 2))
	second := e.recordOutput(t, tn, libs[1].ID, "playlist", "Another playlist", libraryItemIDs(t, tn, libs[1].ID, 2))

	for _, tt := range []struct {
		query string
		want  []string
	}{
		{"", []string{second, first}},
		{"?kind=playlist", []string{second, first}},
		{"?kind=collection", []string{}},
		{"?library=" + libs[0].ID, []string{first}},
		{"?library=" + libs[0].ID + "&kind=collection", []string{}},
	} {
		status, body := e.review(t, s, "GET", "/api/v1/outputs"+tt.query, nil)
		if got := outputIDs(body); status != http.StatusOK || !slices.Equal(got, tt.want) {
			t.Errorf("friend GET outputs%s = %d %v, want %v", tt.query, status, got, tt.want)
		}
	}
}

func TestListAdoptableAcrossLibraries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	s, tn, libs := e.syncedUser(t, "plex-a", fakeAccountToken, store.RoleMember)
	ids := libraryIDsByTitle(libs)
	movies, shorts := ids["Movies"], ids["Shorts"]
	owner := reviewer{s: s, tn: tn, libraryID: movies}
	movieKeys := ratingKeys(t, owner, libraryItemIDs(t, tn, movies, 3)...)

	// Made in Plex, outside Mithrandir.
	if _, err := e.plexWriter(t, owner).CreateCollection(ctx, "1", "Made in Plex", movieKeys[:2]); err != nil {
		t.Fatal(err)
	}
	if _, err := e.plexAs(t, owner).(plex.UserPlaylists).CreatePlaylist(ctx, "Owner picks", movieKeys[1:3]); err != nil {
		t.Fatal(err)
	}
	if _, err := e.plexAs(t, owner).(plex.UserPlaylists).CreatePlaylist(ctx, "Short picks", []string{"9000", "9001"}); err != nil {
		t.Fatal(err)
	}
	e.resyncLater(t, owner)

	// The friend's sync sees the owner's collection too, but Plex reports
	// the server as shared with them.
	fs, ftn, flibs := e.syncedUser(t, "plex-friend", "fake-friend-token", store.RoleMember)
	friend := reviewer{s: fs, tn: ftn, libraryID: flibs[0].ID}
	if _, err := e.plexAs(t, friend).(plex.UserPlaylists).CreatePlaylist(ctx, "Friend picks", []string{"9002"}); err != nil {
		t.Fatal(err)
	}
	e.resyncLater(t, friend)

	type row struct{ kind, title, libraryID, libraryTitle string }
	rows := func(body map[string]any) []row {
		out := []row{}
		list, _ := body["adoptable"].([]any)
		for _, a := range list {
			a := a.(map[string]any)
			out = append(out, row{a["kind"].(string), a["title"].(string), a["libraryId"].(string), a["libraryTitle"].(string)})
		}
		return out
	}

	for _, tt := range []struct {
		name  string
		s     reviewer
		query string
		want  []row
	}{
		{"owner, every library", owner, "", []row{
			{"collection", "Made in Plex", movies, "Movies"},
			{"playlist", "Owner picks", movies, "Movies"},
			{"playlist", "Short picks", shorts, "Shorts"},
		}},
		{"owner, one library", owner, "?library=" + shorts, []row{{"playlist", "Short picks", shorts, "Shorts"}}},
		{"shared user, every library", friend, "", []row{{"playlist", "Friend picks", libraryIDsByTitle(flibs)["Shorts"], "Shorts"}}},
		{"shared user, the library with the collection", friend, "?library=" + libraryIDsByTitle(flibs)["Movies"], []row{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, body := e.review(t, tt.s.s, "GET", "/api/v1/outputs/adoptable"+tt.query, nil)
			if got := rows(body); status != http.StatusOK || !slices.Equal(got, tt.want) {
				t.Fatalf("GET adoptable%s = %d %v, want %v", tt.query, status, got, tt.want)
			}
		})
	}

	t.Run("one library matches the library's own list", func(t *testing.T) {
		for _, lib := range []string{movies, shorts} {
			_, all := e.review(t, s, "GET", "/api/v1/outputs/adoptable?library="+lib, nil)
			_, own := e.review(t, s, "GET", "/api/v1/libraries/"+lib+"/outputs/adoptable", nil)
			if !slices.Equal(adoptableKinds(all), adoptableKinds(own)) {
				t.Errorf("library=%s = %v, library list = %v", lib, adoptableKinds(all), adoptableKinds(own))
			}
		}
	})

	t.Run("a library that is not the user's is not found", func(t *testing.T) {
		for _, lib := range []string{flibs[0].ID, "no-such-library"} {
			if status, _ := e.review(t, s, "GET", "/api/v1/outputs/adoptable?library="+lib, nil); status != http.StatusNotFound {
				t.Errorf("GET adoptable?library=%s = %d, want 404", lib, status)
			}
		}
	})
}

// libraryIDsByTitle maps library titles to IDs.
func libraryIDsByTitle(libs []store.Library) map[string]string {
	out := map[string]string{}
	for _, l := range libs {
		out[l.Title] = l.ID
	}
	return out
}
