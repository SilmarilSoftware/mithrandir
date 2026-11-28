package httpapi

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// allLibrariesUser is a signed-in user with the two synced libraries of
// twoSections and four proposals made a minute apart, alternating between
// them: a collection and a playlist in each.
type allLibrariesUser struct {
	s      auth.Started
	tn     *store.Tenant
	libs   map[string]string // title to ID
	byLib  map[string]string // proposal ID to library ID
	newest []string          // proposal IDs, newest first
	ofKind map[string][]string
}

func (e *authEnv) newAllLibrariesUser(t *testing.T, plexUUID, accountToken string) allLibrariesUser {
	t.Helper()
	ctx := context.Background()
	s, tn, libs := e.syncedUser(t, plexUUID, accountToken, store.RoleMember)
	if len(libs) != 2 {
		t.Fatalf("Libraries = %v, want two", libs)
	}
	u := allLibrariesUser{s: s, tn: tn, libs: map[string]string{}, byLib: map[string]string{}, ofKind: map[string][]string{}}
	runs := map[string]string{}
	items := map[string][]string{}
	for _, l := range libs {
		u.libs[l.Title] = l.ID
		run, err := tn.CreateProposalRun(ctx, l.ID, "auto")
		if err != nil {
			t.Fatal(err)
		}
		runs[l.ID] = run.ID
		stored, err := tn.LibraryItems(ctx, l.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range stored {
			items[l.ID] = append(items[l.ID], it.ID)
		}
	}
	for _, c := range []struct{ lib, target string }{
		{"Movies", "collection"}, {"Shorts", "collection"}, {"Movies", "playlist"}, {"Shorts", "playlist"},
	} {
		e.advance(time.Minute)
		lib := u.libs[c.lib]
		p, err := tn.CreateProposal(ctx, store.NewProposal{
			RunID: runs[lib], Type: "series", Title: c.lib + " " + c.target, Target: c.target, ItemIDs: items[lib][:3],
		})
		if err != nil {
			t.Fatal(err)
		}
		u.byLib[p.ID] = lib
		u.newest = append([]string{p.ID}, u.newest...)
		u.ofKind[c.target] = append([]string{p.ID}, u.ofKind[c.target]...)
	}
	return u
}

func TestListProposalsAcrossLibraries(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	u := e.newAllLibrariesUser(t, "plex-a", fakeAccountToken)
	other := e.newAllLibrariesUser(t, "plex-b", fakeAccountToken)

	// Reject the second oldest, so that a state filter has something to
	// leave out.
	rejected := u.newest[2]
	if status, body := e.review(t, u.s, "POST", "/api/v1/proposals/"+rejected+"/state", map[string]any{"state": "rejected"}); status != http.StatusOK {
		t.Fatalf("reject = %d %v", status, body)
	}
	staged := slices.DeleteFunc(slices.Clone(u.newest), func(id string) bool { return id == rejected })
	movies := u.libs["Movies"]

	tests := []struct {
		name, query string
		want        []string
	}{
		{"every library, newest first", "", u.newest},
		{"a page across libraries", "?offset=1&limit=2", u.newest[1:3]},
		{"staged only", "?state=staged", staged},
		{"playlists only", "?target=playlist", u.ofKind["playlist"]},
		{"collections only", "?target=collection", u.ofKind["collection"]},
		{"one library", "?library=" + movies, []string{u.newest[1], u.newest[3]}},
		{"one library, one target", "?library=" + movies + "&target=playlist", []string{u.newest[1]}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := e.review(t, u.s, "GET", "/api/v1/proposals"+tt.query, nil)
			if got := proposalIDs(body); status != http.StatusOK || !slices.Equal(got, tt.want) {
				t.Fatalf("GET proposals%s = %d %v, want %v", tt.query, status, got, tt.want)
			}
			for _, p := range body["proposals"].([]any) {
				p := p.(map[string]any)
				lib := u.byLib[p["id"].(string)]
				title := map[string]string{u.libs["Movies"]: "Movies", u.libs["Shorts"]: "Shorts"}[lib]
				if p["libraryId"] != lib || p["libraryTitle"] != title {
					t.Errorf("row %v library = %v %v, want %s %s", p["id"], p["libraryId"], p["libraryTitle"], lib, title)
				}
				if posters, _ := p["posters"].([]any); len(posters) != 3 || p["source"] != "auto" || p["itemCount"] != float64(3) {
					t.Errorf("row %v = %v, want three posters, three items and source auto", p["id"], p)
				}
			}
		})
	}

	t.Run("one library matches the library's own list", func(t *testing.T) {
		for _, q := range []string{"", "&state=staged", "&target=collection", "&offset=1&limit=1"} {
			_, all := e.review(t, u.s, "GET", "/api/v1/proposals?library="+movies+q, nil)
			_, own := e.review(t, u.s, "GET", "/api/v1/libraries/"+movies+"/proposals?"+q, nil)
			if !slices.Equal(proposalIDs(all), proposalIDs(own)) {
				t.Errorf("library=%s%s = %v, library list = %v", movies, q, proposalIDs(all), proposalIDs(own))
			}
		}
	})

	t.Run("a library that is not the user's is not found", func(t *testing.T) {
		for _, lib := range []string{other.libs["Movies"], "no-such-library"} {
			if status, body := e.review(t, u.s, "GET", "/api/v1/proposals?library="+lib, nil); status != http.StatusNotFound {
				t.Errorf("GET proposals?library=%s = %d %v, want 404", lib, status, body)
			}
		}
	})

	t.Run("staged entries match the home count", func(t *testing.T) {
		assertStagedMatchesHome(t, e, u.s)
	})

	t.Run("signed out", func(t *testing.T) {
		if resp, _ := e.do(t, req{method: "GET", path: "/api/v1/proposals"}); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET proposals signed out = %d, want 401", resp.StatusCode)
		}
	})
}

func TestListProposalsAcrossLibrariesForASharedUser(t *testing.T) {
	t.Parallel()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	owner := e.newAllLibrariesUser(t, "plex-a", fakeAccountToken)
	// Plex reports the server as shared with the friend, so their
	// collection proposals do not exist for them.
	friend := e.newAllLibrariesUser(t, "plex-friend", "fake-friend-token")

	tests := []struct {
		query string
		want  []string
	}{
		{"", friend.ofKind["playlist"]},
		{"?target=playlist", friend.ofKind["playlist"]},
		{"?target=collection", []string{}},
		{"?library=" + friend.libs["Shorts"], friend.ofKind["playlist"][:1]},
		{"?library=" + friend.libs["Shorts"] + "&target=collection", []string{}},
	}
	for _, tt := range tests {
		status, body := e.review(t, friend.s, "GET", "/api/v1/proposals"+tt.query, nil)
		if got := proposalIDs(body); status != http.StatusOK || !slices.Equal(got, tt.want) {
			t.Errorf("friend GET proposals%s = %d %v, want %v", tt.query, status, got, tt.want)
		}
	}
	if status, _ := e.review(t, friend.s, "GET", "/api/v1/proposals?library="+owner.libs["Movies"], nil); status != http.StatusNotFound {
		t.Errorf("friend GET proposals?library=<owner's library> = %d, want 404", status)
	}
	assertStagedMatchesHome(t, e, friend.s)
	assertStagedMatchesHome(t, e, owner.s)
}

// assertStagedMatchesHome checks that the staged entries of the list across
// libraries add up to the home summary's count.
func assertStagedMatchesHome(t *testing.T, e *authEnv, s auth.Started) {
	t.Helper()
	_, list := e.review(t, s, "GET", "/api/v1/proposals?state=staged&limit=200", nil)
	_, home := e.review(t, s, "GET", "/api/v1/home", nil)
	if got := float64(len(proposalIDs(list))); got == 0 || got != home["stagedProposals"] {
		t.Errorf("staged entries = %v, home stagedProposals = %v", got, home["stagedProposals"])
	}
}
