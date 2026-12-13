package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func adoptableTitles(as []Adoptable) []string {
	out := []string{}
	for _, a := range as {
		out = append(out, a.Kind+" "+a.Title)
	}
	return out
}

func TestAdoptRecordsAnExistingCollectionOrPlaylist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	conn := mustConnection(t, tn, "conn-a")
	movies, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	shorts, err := tn.SaveLibrary(ctx, conn.ID, "2", "Shorts", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	items := []CatalogItem{{RatingKey: "10", MediaType: "movie", Title: "Alpha"}, {RatingKey: "11", MediaType: "movie", Title: "Beta"}}
	if _, err := tn.SaveLibraryItems(ctx, movies.ID, "sync-1", items); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.SaveLibraryItems(ctx, shorts.ID, "sync-1", []CatalogItem{{RatingKey: "20", MediaType: "movie", Title: "Gamma"}}); err != nil {
		t.Fatal(err)
	}
	cols := []CatalogCollection{
		{RatingKey: "70", Title: "Westerns", ItemRatingKeys: []string{"11", "10"}},
		{RatingKey: "71", Title: "Recently Added", Smart: true, ItemRatingKeys: []string{"10"}},
	}
	if _, err := tn.FinishLibrarySync(ctx, movies.ID, "sync-1", time.Time{}, cols); err != nil {
		t.Fatal(err)
	}
	// The mirror keeps a smart collection, but it cannot be adopted.
	if got, err := tn.PlexCollections(ctx, movies.ID); err != nil || len(got) != 2 || !got[0].Smart || got[1].Smart {
		t.Fatalf("PlexCollections = %+v, %v, want smart Recently Added and regular Westerns", got, err)
	}
	read := []CatalogPlaylist{
		{RatingKey: "80", Title: "Picks", Entries: []PlaylistEntry{{"1", "11"}, {"2", "10"}, {"3", "11"}}},
		{RatingKey: "81", Title: "Mixed", Entries: []PlaylistEntry{{"4", "10"}, {"5", "20"}}},
	}
	for _, lib := range []Library{movies, shorts} {
		if err := tn.SaveLibraryPlaylists(ctx, lib.ID, "sync-1", read); err != nil {
			t.Fatal(err)
		}
	}

	// A playlist under two libraries cannot be adopted; collections only
	// when asked for.
	as, err := tn.AdoptableOutputs(ctx, movies.ID, true)
	if got := adoptableTitles(as); err != nil || len(got) != 2 || got[0] != "collection Westerns" || got[1] != "playlist Picks" {
		t.Fatalf("AdoptableOutputs = %v, %v", got, err)
	}
	if picks := as[1].Items; len(picks) != 2 || picks[0].Title != "Beta" || picks[1].Title != "Alpha" {
		t.Errorf("Picks items = %+v, want Beta then Alpha once each", picks)
	}
	if as, _ := tn.AdoptableOutputs(ctx, movies.ID, false); len(as) != 1 || as[0].Kind != "playlist" {
		t.Errorf("AdoptableOutputs without collections = %v", adoptableTitles(as))
	}
	if as, _ := other.AdoptableOutputs(ctx, movies.ID, true); len(as) != 0 {
		t.Errorf("another user's AdoptableOutputs = %v, want none", adoptableTitles(as))
	}

	o, err := tn.AdoptOutput(ctx, Adoption{LibraryID: movies.ID, Kind: "playlist", RatingKey: "80", Title: "Picks", ItemRatingKeys: []string{"11", "10", "11"}})
	if err != nil {
		t.Fatal(err)
	}
	if o.Kind != "playlist" || o.Title != "Picks" || o.LastProposalID != "" || !o.LastSyncedAt.IsZero() {
		t.Errorf("adopted output = %+v", o)
	}
	if got, _ := tn.ManagedOutputItems(ctx, o.ID); len(got) != 2 || got[0].Title != "Beta" || got[1].Title != "Alpha" {
		t.Errorf("recorded items = %+v, want Beta then Alpha", got)
	}
	if as, _ := tn.AdoptableOutputs(ctx, movies.ID, true); len(as) != 1 || as[0].Title != "Westerns" {
		t.Errorf("after adopting, AdoptableOutputs = %v, want Westerns only", adoptableTitles(as))
	}

	cases := []struct {
		name string
		tn   *Tenant
		a    Adoption
		want error
	}{
		{"the same playlist again", tn, Adoption{LibraryID: movies.ID, Kind: "playlist", RatingKey: "80", ItemRatingKeys: []string{"10"}}, ErrAlreadyManaged},
		{"the same playlist in another library", tn, Adoption{LibraryID: shorts.ID, Kind: "playlist", RatingKey: "80", ItemRatingKeys: []string{"20"}}, ErrAlreadyManaged},
		{"a film from another library", tn, Adoption{LibraryID: movies.ID, Kind: "collection", RatingKey: "70", ItemRatingKeys: []string{"10", "20"}}, ErrUnknownItem},
		{"into a foreign library", other, Adoption{LibraryID: movies.ID, Kind: "collection", RatingKey: "70"}, ErrNotFound},
	}
	for _, c := range cases {
		if _, err := c.tn.AdoptOutput(ctx, c.a); !errors.Is(err, c.want) {
			t.Errorf("%s: AdoptOutput = %v, want %v", c.name, err, c.want)
		}
	}
	// A refused adoption records nothing.
	if outs, _ := tn.ManagedOutputs(ctx); len(outs) != 1 {
		t.Errorf("ManagedOutputs = %+v, want only Picks", outs)
	}

	// A gone library lists no playlists and cannot adopt.
	if _, err := tn.MarkGoneLibraries(ctx, conn.ID, []string{"1"}); err != nil {
		t.Fatal(err)
	}
	if pls, err := tn.PlexPlaylists(ctx, shorts.ID); err != nil || len(pls) != 0 {
		t.Errorf("gone library's PlexPlaylists = %+v, %v, want none", pls, err)
	}
	if _, err := tn.AdoptOutput(ctx, Adoption{LibraryID: shorts.ID, Kind: "playlist", RatingKey: "81"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("AdoptOutput into a gone library = %v, want ErrNotFound", err)
	}
}

func TestReplaceOutputItemsRecordsWhatPlexHolds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	items := []CatalogItem{
		{RatingKey: "10", MediaType: "movie", Title: "Alpha"},
		{RatingKey: "11", MediaType: "movie", Title: "Beta"},
		{RatingKey: "12", MediaType: "movie", Title: "Gamma"},
	}
	if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", items); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, []CatalogCollection{{RatingKey: "70", Title: "Westerns", ItemRatingKeys: []string{"10", "11"}}}); err != nil {
		t.Fatal(err)
	}
	o, err := tn.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: "70", Title: "Westerns", ItemRatingKeys: []string{"10", "11"}})
	if err != nil {
		t.Fatal(err)
	}
	keys := func() []string {
		recorded, _, err := tn.OutputEdit(ctx, o.ID)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range recorded {
			out = append(out, it.RatingKey)
		}
		return out
	}

	if changed, err := tn.ReplaceOutputItems(ctx, o.ID, []string{"10", "11"}); err != nil || changed {
		t.Errorf("same films = %v, %v; want unchanged", changed, err)
	}
	if changed, err := tn.ReplaceOutputItems(ctx, o.ID, []string{"12", "10", "12"}); err != nil || !changed {
		t.Fatalf("new films = %v, %v; want changed", changed, err)
	}
	if got := keys(); len(got) != 2 || got[0] != "12" || got[1] != "10" {
		t.Errorf("recorded = %v, want 12 then 10 once each", got)
	}
	if after, _ := tn.ManagedOutput(ctx, o.ID); !after.LastSyncedAt.IsZero() {
		t.Errorf("lastSyncedAt = %v, want none: nothing was written to Plex", after.LastSyncedAt)
	}
	if _, err := tn.ReplaceOutputItems(ctx, o.ID, []string{"10", "99"}); !errors.Is(err, ErrUnknownItem) {
		t.Errorf("an unknown film = %v, want ErrUnknownItem", err)
	}
	if got := keys(); len(got) != 2 || got[0] != "12" {
		t.Errorf("recorded after a refused replace = %v, want unchanged", got)
	}
	if _, err := other.ReplaceOutputItems(ctx, o.ID, []string{"10"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user = %v, want ErrNotFound", err)
	}
}
