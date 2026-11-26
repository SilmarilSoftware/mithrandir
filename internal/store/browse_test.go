package store

import (
	"context"
	"testing"
)

func TestLiveItemsKeepsOrderAndLeavesOutGoneItems(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, _ := mustLibraryItems(t, a, "conn-a", "Alpha", "Beta", "Gamma")
	items, err := a.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	id := map[string]string{}
	for _, it := range items {
		id[it.Title] = it.ID
	}
	// A second sync no longer sees Beta.
	if err := a.SaveLibraryItems(ctx, lib.ID, "sync-2", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Alpha"}, {RatingKey: "c", MediaType: "movie", Title: "Gamma"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.FinishLibrarySync(ctx, lib.ID, "sync-2", nil); err != nil {
		t.Fatal(err)
	}

	got, err := a.LiveItems(ctx, lib.ID, []string{id["Gamma"], "unknown", id["Beta"], id["Alpha"], id["Gamma"]})
	if err != nil || len(got) != 2 || got[0].Title != "Gamma" || got[1].Title != "Alpha" {
		t.Errorf("LiveItems = %+v, %v, want Gamma then Alpha once each", got, err)
	}
	if got, err := a.LiveItems(ctx, lib.ID, nil); err != nil || got == nil || len(got) != 0 {
		t.Errorf("LiveItems of no IDs = %#v, %v, want an empty list", got, err)
	}
	if got, _ := b.LiveItems(ctx, lib.ID, []string{id["Alpha"]}); len(got) != 0 {
		t.Errorf("other user's LiveItems of a foreign library = %+v, want none", got)
	}
}
