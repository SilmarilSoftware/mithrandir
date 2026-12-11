package store

import (
	"context"
	"errors"
	"testing"
)

func TestLibraryPlaylistsMirrorTheUsersOwnPlaylists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	movies, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	other, err := tn.SaveLibrary(ctx, conn.ID, "2", "Other", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	items := []CatalogItem{{RatingKey: "10", MediaType: "movie", Title: "Alpha"}, {RatingKey: "11", MediaType: "movie", Title: "Beta"}}
	if _, err := tn.SaveLibraryItems(ctx, movies.ID, "sync-1", items); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.SaveLibraryItems(ctx, other.ID, "sync-1", []CatalogItem{{RatingKey: "20", MediaType: "movie", Title: "Gamma"}}); err != nil {
		t.Fatal(err)
	}

	read := []CatalogPlaylist{
		// Beta twice, and an entry from the other library.
		{RatingKey: "80", Title: "Picks", Entries: []PlaylistEntry{{"1", "11"}, {"2", "20"}, {"3", "10"}, {"4", "11"}}},
		{RatingKey: "81", Title: "Elsewhere", Entries: []PlaylistEntry{{"5", "20"}}},
		{RatingKey: "82", Title: "Empty"},
	}
	for _, lib := range []Library{movies, other} {
		if err := tn.SaveLibraryPlaylists(ctx, lib.ID, "sync-1", read); err != nil {
			t.Fatal(err)
		}
	}
	pls, err := tn.PlexPlaylists(ctx, movies.ID)
	if err != nil || len(pls) != 1 {
		t.Fatalf("PlexPlaylists(Movies) = %+v, %v, want Picks only", pls, err)
	}
	picks := pls[0]
	want := []PlaylistEntry{{"1", "11"}, {"3", "10"}, {"4", "11"}}
	if picks.Title != "Picks" || picks.RatingKey != "80" || !equalEntries(picks.Entries, want) {
		t.Errorf("Picks = %+v, want entries %v", picks, want)
	}
	if pls, _ := tn.PlexPlaylists(ctx, other.ID); len(pls) != 2 || pls[0].Title != "Elsewhere" || pls[1].Title != "Picks" ||
		!equalEntries(pls[1].Entries, []PlaylistEntry{{"2", "20"}}) {
		t.Errorf("PlexPlaylists(Other) = %+v, want Elsewhere and Picks with Gamma", pls)
	}
	if got, err := tn.PlexPlaylist(ctx, picks.ID); err != nil || !equalEntries(got.Entries, want) || got.LibraryID != movies.ID {
		t.Errorf("PlexPlaylist = %+v, %v", got, err)
	}

	// Emptied in Plex, Picks stays known to Movies; a playlist that moved
	// to another library leaves; one Plex no longer has is removed.
	read = []CatalogPlaylist{{RatingKey: "80", Title: "Picks, emptied"}}
	if err := tn.SaveLibraryPlaylists(ctx, movies.ID, "sync-2", read); err != nil {
		t.Fatal(err)
	}
	if pls, _ := tn.PlexPlaylists(ctx, movies.ID); len(pls) != 1 || pls[0].ID != picks.ID || pls[0].Title != "Picks, emptied" || len(pls[0].Entries) != 0 {
		t.Errorf("after emptying, PlexPlaylists = %+v, want Picks with no entries", pls)
	}
	read = []CatalogPlaylist{{RatingKey: "80", Title: "Picks", Entries: []PlaylistEntry{{"6", "20"}}}}
	if err := tn.SaveLibraryPlaylists(ctx, movies.ID, "sync-3", read); err != nil {
		t.Fatal(err)
	}
	if pls, _ := tn.PlexPlaylists(ctx, movies.ID); len(pls) != 0 {
		t.Errorf("after moving, PlexPlaylists(Movies) = %+v, want none", pls)
	}
	if err := tn.SaveLibraryPlaylists(ctx, other.ID, "sync-3", nil); err != nil {
		t.Fatal(err)
	}
	if pls, _ := tn.PlexPlaylists(ctx, other.ID); len(pls) != 0 {
		t.Errorf("after removal, PlexPlaylists(Other) = %+v, want none", pls)
	}
	if _, err := tn.PlexPlaylist(ctx, picks.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("removed PlexPlaylist = %v, want ErrNotFound", err)
	}
}

func TestPlaylistsAreScopedToTheirUser(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, err := a.SaveLibrary(ctx, mustConnection(t, a, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{{RatingKey: "10", MediaType: "movie", Title: "Alpha"}}); err != nil {
		t.Fatal(err)
	}
	read := []CatalogPlaylist{{RatingKey: "80", Title: "Mine", Entries: []PlaylistEntry{{"1", "10"}}}}
	if err := a.SaveLibraryPlaylists(ctx, lib.ID, "sync-1", read); err != nil {
		t.Fatal(err)
	}
	pls, err := a.PlexPlaylists(ctx, lib.ID)
	if err != nil || len(pls) != 1 {
		t.Fatalf("PlexPlaylists = %+v, %v", pls, err)
	}

	if _, err := b.PlexPlaylist(ctx, pls[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's PlexPlaylist = %v, want ErrNotFound", err)
	}
	if got, err := b.PlexPlaylists(ctx, lib.ID); err != nil || len(got) != 0 {
		t.Errorf("another user's PlexPlaylists = %+v, %v, want none", got, err)
	}
	if err := b.SaveLibraryPlaylists(ctx, lib.ID, "sync-x", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveLibraryPlaylists into a foreign library = %v, want ErrNotFound", err)
	}
	if got, _ := a.PlexPlaylists(ctx, lib.ID); len(got) != 1 {
		t.Errorf("the owner's playlists after a foreign save = %+v, want Mine kept", got)
	}
}

func equalEntries(got, want []PlaylistEntry) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
