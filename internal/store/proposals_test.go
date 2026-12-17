package store

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// mustLibraryItems saves a library on a new connection with one item per
// title and returns the library and its item IDs in title order.
func mustLibraryItems(t *testing.T, tn *Tenant, connID string, titles ...string) (Library, []string) {
	t.Helper()
	ctx := context.Background()
	conn := mustConnection(t, tn, connID)
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	items := make([]CatalogItem, 0, len(titles))
	for i, title := range titles {
		items = append(items, CatalogItem{RatingKey: string(rune('a' + i)), MediaType: "movie", Title: title})
	}
	if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", items); err != nil {
		t.Fatal(err)
	}
	stored, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(stored))
	for _, it := range stored {
		ids = append(ids, it.ID)
	}
	return lib, ids
}

func TestProposalRunsAndProposals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta", "Gamma")

	first, err := tn.CreateProposalRun(ctx, lib.ID, "auto")
	if err != nil || first.LibraryID != lib.ID || first.Source != "auto" || !first.CreatedAt.Equal(t0) {
		t.Fatalf("CreateProposalRun = %+v, %v", first, err)
	}
	*now = now.Add(time.Minute)
	second, err := tn.CreateProposalRun(ctx, lib.ID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	runs, err := tn.ProposalRuns(ctx, lib.ID)
	if err != nil || len(runs) != 2 || runs[0].ID != second.ID || runs[1].ID != first.ID {
		t.Fatalf("ProposalRuns = %+v, %v, want newest first", runs, err)
	}
	if _, err := tn.CreateProposalRun(ctx, lib.ID, "manual"); err == nil {
		t.Error("CreateProposalRun with an unknown source succeeded")
	}

	p, err := tn.CreateProposal(ctx, NewProposal{
		RunID: first.ID, Type: "series", Title: "The Alphas", Explanation: "A sequel pair",
		Target: "collection", ItemIDs: []string{items[2], items[0]},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.State != "staged" || p.RunID != first.ID || p.Title != "The Alphas" || p.Explanation != "A sequel pair" ||
		p.Type != "series" || p.Target != "collection" || !slices.Equal(p.ItemIDs, []string{items[2], items[0]}) {
		t.Errorf("CreateProposal = %+v", p)
	}
	q, err := tn.CreateProposal(ctx, NewProposal{RunID: first.ID, Type: "genre", Title: "Empty", Target: "playlist"})
	if err != nil {
		t.Fatal(err)
	}
	for name, np := range map[string]NewProposal{
		"unknown type":   {RunID: first.ID, Type: "mood", Title: "X", Target: "collection"},
		"unknown target": {RunID: first.ID, Type: "genre", Title: "X", Target: "shelf"},
		"empty title":    {RunID: first.ID, Type: "genre", Target: "collection"},
	} {
		if _, err := tn.CreateProposal(ctx, np); err == nil {
			t.Errorf("CreateProposal with %s succeeded", name)
		}
	}
	got, err := tn.Proposals(ctx, first.ID)
	if err != nil || len(got) != 2 || got[0].ID != p.ID || got[1].ID != q.ID ||
		!slices.Equal(got[0].ItemIDs, p.ItemIDs) || len(got[1].ItemIDs) != 0 {
		t.Fatalf("Proposals = %+v, %v", got, err)
	}
	if got, err := tn.Proposals(ctx, second.ID); err != nil || len(got) != 0 {
		t.Errorf("Proposals of an empty run = %+v, %v", got, err)
	}
}

func TestProposalItemsMustComeFromTheRunsLibrary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha")
	_, otherItems := mustLibraryItems(t, tn, "conn-b", "Elsewhere")
	run, err := tn.CreateProposalRun(ctx, lib.ID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	np := NewProposal{RunID: run.ID, Type: "genre", Title: "Mixed", Target: "collection", ItemIDs: []string{items[0], otherItems[0]}}
	if _, err := tn.CreateProposal(ctx, np); !errors.Is(err, ErrNotFound) {
		t.Fatalf("CreateProposal with another library's item = %v, want ErrNotFound", err)
	}
	if got, _ := tn.Proposals(ctx, run.ID); len(got) != 0 {
		t.Errorf("a failed CreateProposal left %+v", got)
	}
}

func TestProposalStateAndItemEdits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta", "Gamma")
	run, err := tn.CreateProposalRun(ctx, lib.ID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	p, err := tn.CreateProposal(ctx, NewProposal{RunID: run.ID, Type: "genre", Title: "G", Target: "collection", ItemIDs: items[:1]})
	if err != nil {
		t.Fatal(err)
	}

	// Staged and approved proposals take item edits.
	if err := tn.SetProposalItems(ctx, p.ID, []string{items[1], items[0]}); err != nil {
		t.Fatalf("SetProposalItems while staged = %v", err)
	}
	if err := tn.SetProposalState(ctx, p.ID, "staged", "approved"); err != nil {
		t.Fatal(err)
	}
	if err := tn.SetProposalItems(ctx, p.ID, []string{items[2]}); err != nil {
		t.Fatalf("SetProposalItems while approved = %v", err)
	}
	if got, _ := tn.Proposal(ctx, p.ID); got.State != "approved" || !slices.Equal(got.ItemIDs, []string{items[2]}) {
		t.Errorf("Proposal = %+v", got)
	}

	// The state is a compare-and-swap.
	if err := tn.SetProposalState(ctx, p.ID, "staged", "rejected"); !errors.Is(err, ErrStateChanged) {
		t.Errorf("SetProposalState from a stale state = %v, want ErrStateChanged", err)
	}
	if err := tn.SetProposalState(ctx, p.ID, "approved", "nonsense"); err == nil {
		t.Error("SetProposalState to an unknown state succeeded")
	}

	// Rejected and applying proposals do not, and a failed edit changes nothing.
	for _, step := range [][2]string{{"approved", "rejected"}, {"rejected", "approved"}, {"approved", "applying"}} {
		if err := tn.SetProposalState(ctx, p.ID, step[0], step[1]); err != nil {
			t.Fatal(err)
		}
		if step[1] == "approved" {
			continue
		}
		if err := tn.SetProposalItems(ctx, p.ID, items); !errors.Is(err, ErrNotEditable) {
			t.Errorf("SetProposalItems while %s = %v, want ErrNotEditable", step[1], err)
		}
	}
	if got, _ := tn.Proposal(ctx, p.ID); !slices.Equal(got.ItemIDs, []string{items[2]}) {
		t.Errorf("items after refused edits = %v", got.ItemIDs)
	}
	if err := tn.SetProposalItems(ctx, "missing", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetProposalItems on a missing proposal = %v, want ErrNotFound", err)
	}
	if err := tn.SetProposalState(ctx, "missing", "staged", "approved"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetProposalState on a missing proposal = %v, want ErrNotFound", err)
	}
}

func TestProposalsAreScopedToTheirOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	libA, itemsA := mustLibraryItems(t, a, "conn-a", "Alpha")
	libB, itemsB := mustLibraryItems(t, b, "conn-b", "Beta")
	runA, err := a.CreateProposalRun(ctx, libA.ID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	pA, err := a.CreateProposal(ctx, NewProposal{RunID: runA.ID, Type: "genre", Title: "A", Target: "collection", ItemIDs: itemsA})
	if err != nil {
		t.Fatal(err)
	}
	runB, err := b.CreateProposalRun(ctx, libB.ID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	pB, err := b.CreateProposal(ctx, NewProposal{RunID: runB.ID, Type: "genre", Title: "B", Target: "playlist", ItemIDs: itemsB})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := b.CreateProposalRun(ctx, libA.ID, "auto"); !errors.Is(err, ErrNotFound) {
		t.Errorf("CreateProposalRun in a foreign library = %v, want ErrNotFound", err)
	}
	if _, err := b.ProposalRun(ctx, runA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("ProposalRun of a foreign run = %v, want ErrNotFound", err)
	}
	if runs, _ := b.ProposalRuns(ctx, libA.ID); len(runs) != 0 {
		t.Errorf("ProposalRuns of a foreign library = %v, want none", runs)
	}
	if _, err := b.CreateProposal(ctx, NewProposal{RunID: runA.ID, Type: "genre", Title: "X", Target: "playlist"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("CreateProposal in a foreign run = %v, want ErrNotFound", err)
	}
	if _, err := b.Proposal(ctx, pA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Proposal of a foreign proposal = %v, want ErrNotFound", err)
	}
	if got, _ := b.Proposals(ctx, runA.ID); len(got) != 0 {
		t.Errorf("Proposals of a foreign run = %v, want none", got)
	}
	if err := b.SetProposalState(ctx, pA.ID, "staged", "rejected"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetProposalState on a foreign proposal = %v, want ErrNotFound", err)
	}
	if err := b.SetProposalItems(ctx, pA.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetProposalItems on a foreign proposal = %v, want ErrNotFound", err)
	}
	if err := b.SetProposalItems(ctx, pB.ID, itemsA); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetProposalItems with a foreign item = %v, want ErrNotFound", err)
	}

	got, err := a.Proposal(ctx, pA.ID)
	if err != nil || got.State != "staged" || !slices.Equal(got.ItemIDs, itemsA) {
		t.Errorf("owner's proposal after the other user's attempts = %+v, %v", got, err)
	}
	if got, _ := b.Proposal(ctx, pB.ID); !slices.Equal(got.ItemIDs, itemsB) {
		t.Errorf("other user's proposal after a refused edit = %+v", got)
	}
}

func TestLibraryProposalsAndEdits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta", "Gamma")
	other, otherItems := mustLibraryItems(t, tn, "conn-b", "Delta")
	run, err := tn.CreateProposalRun(ctx, lib.ID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	col, err := tn.CreateProposal(ctx, NewProposal{RunID: run.ID, Type: "series", Title: "Col", Target: "collection", ItemIDs: items[:2]})
	if err != nil {
		t.Fatal(err)
	}
	pl, err := tn.CreateProposal(ctx, NewProposal{RunID: run.ID, Type: "genre", Title: "Pl", Target: "playlist", ItemIDs: items[2:]})
	if err != nil {
		t.Fatal(err)
	}
	if err := tn.SetProposalState(ctx, pl.ID, "staged", "rejected"); err != nil {
		t.Fatal(err)
	}

	ids := func(f ProposalFilter, libID string) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 50
		}
		got, err := tn.LibraryProposals(ctx, libID, f)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, p := range got {
			out = append(out, p.ID)
		}
		return out
	}
	tests := []struct {
		name string
		lib  string
		f    ProposalFilter
		want []string
	}{
		{"all", lib.ID, ProposalFilter{}, []string{col.ID, pl.ID}},
		{"by state", lib.ID, ProposalFilter{State: "rejected"}, []string{pl.ID}},
		{"by target", lib.ID, ProposalFilter{Target: "collection"}, []string{col.ID}},
		{"by run", lib.ID, ProposalFilter{RunID: run.ID}, []string{col.ID, pl.ID}},
		{"by unknown run", lib.ID, ProposalFilter{RunID: "nope"}, []string{}},
		{"paged", lib.ID, ProposalFilter{Offset: 1, Limit: 1}, []string{pl.ID}},
		{"other library", other.ID, ProposalFilter{}, []string{}},
	}
	for _, tt := range tests {
		if got := ids(tt.f, tt.lib); !slices.Equal(got, tt.want) {
			t.Errorf("%s: LibraryProposals = %v, want %v", tt.name, got, tt.want)
		}
	}
	if got, _ := tn.LibraryProposals(ctx, lib.ID, ProposalFilter{Target: "collection", Limit: 5}); len(got) != 1 || got[0].ItemCount != 2 {
		t.Errorf("LibraryProposals item count = %+v, want 2", got)
	}

	title := "Renamed"
	if err := tn.EditProposal(ctx, col.ID, ProposalEdit{Title: &title, ItemIDs: []string{items[2], items[0]}}); err != nil {
		t.Fatal(err)
	}
	got, err := tn.ProposalItems(ctx, col.ID)
	if err != nil || len(got) != 2 || got[0].Title != "Gamma" || got[1].Title != "Alpha" {
		t.Errorf("ProposalItems after edit = %+v, %v, want Gamma, Alpha", got, err)
	}
	if p, _ := tn.Proposal(ctx, col.ID); p.Title != "Renamed" {
		t.Errorf("title after edit = %q", p.Title)
	}
	// A failed edit changes nothing.
	bad := "Bad"
	if err := tn.EditProposal(ctx, col.ID, ProposalEdit{Title: &bad, ItemIDs: otherItems}); !errors.Is(err, ErrUnknownItem) {
		t.Errorf("edit with another library's item = %v, want ErrUnknownItem", err)
	}
	if p, _ := tn.Proposal(ctx, col.ID); p.Title != "Renamed" || !slices.Equal(p.ItemIDs, []string{items[2], items[0]}) {
		t.Errorf("after failed edit = %+v, want it unchanged", p)
	}
	if err := tn.SetProposalState(ctx, col.ID, "staged", "approved"); err != nil {
		t.Fatal(err)
	}
	if err := tn.SetProposalState(ctx, col.ID, "approved", "applying"); err != nil {
		t.Fatal(err)
	}
	if err := tn.EditProposal(ctx, col.ID, ProposalEdit{Title: &bad}); !errors.Is(err, ErrNotEditable) {
		t.Errorf("rename while applying = %v, want ErrNotEditable", err)
	}
	if err := tn.EditProposal(ctx, "nope", ProposalEdit{Title: &bad}); !errors.Is(err, ErrNotFound) {
		t.Errorf("edit unknown proposal = %v, want ErrNotFound", err)
	}
}

func TestCollectionOverlaps(t *testing.T) {
	t.Parallel()
	rows := []db.ListProposalItemPlexCollectionsRow{
		{ItemID: "i1", CollectionID: "c1", Title: "Zeta"},
		{ItemID: "i1", CollectionID: "c2", Title: "Alpha"},
		{ItemID: "i2", CollectionID: "c2", Title: "Alpha"},
		{ItemID: "i3", CollectionID: "c3", Title: "Beta"},
	}
	got := collectionOverlaps(rows)
	want := ProposalCollections{InCollection: 3, Collections: []CollectionOverlap{
		{Title: "Alpha", ItemCount: 2}, {Title: "Beta", ItemCount: 1}, {Title: "Zeta", ItemCount: 1},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collectionOverlaps = %+v, want %+v", got, want)
	}
	if got := collectionOverlaps(nil); got.InCollection != 0 || got.Collections == nil || len(got.Collections) != 0 {
		t.Errorf("collectionOverlaps(nil) = %+v, want zero with an empty list", got)
	}
}

// Migration 0060 drops a last word "Collection" or "Playlist" from the
// titles of staged proposals nobody has touched, as proposals.CleanTitle
// does for new ones, and leaves every other title as it was: a person's
// edit, an approved proposal's, an addition's.
func TestMigrationDropsTheCollectionWordFromWaitingTitles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tn.SaveLibraryItems(ctx, lib.ID, "sync-1", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Alpha", Studio: "The Criterion Collection"},
		{RatingKey: "b", MediaType: "movie", Title: "Beta", Labels: []string{"Road Trip Playlist"}},
		{RatingKey: "c", MediaType: "movie", Title: "Gamma"},
		{RatingKey: "d", MediaType: "movie", Title: "Delta"},
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, it := range stored {
		ids[it.Title] = it.ID
	}
	run, err := tn.CreateProposalRun(ctx, lib.ID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	plain := []string{"Gamma", "Delta"}
	type check struct{ id, title, want string }
	var checks []check
	for _, c := range []struct {
		title, target, state, output string
		items                        []string
		edit                         string
		want                         string
	}{
		{title: "Evangelion Collection", want: "Evangelion"},
		{title: "Demon Slayer: Kimetsu no Yaiba COLLECTION", want: "Demon Slayer: Kimetsu no Yaiba"},
		{title: "Night Drives - Playlist", target: "playlist", want: "Night Drives"},
		{title: "Glimmerfall Collection", state: "approved", want: "Glimmerfall Collection"},
		{title: "Family Night", edit: "Family Collection", want: "Family Collection"},
		{title: "Kids Collection", edit: "Kids Collection", want: "Kids Collection"},
		{title: "The Criterion Collection", items: []string{"Alpha", "Gamma"}, want: "The Criterion Collection"},
		{title: "Road Trip Playlist", target: "playlist", items: []string{"Beta", "Delta"}, want: "Road Trip Playlist"},
		{title: "Beta Collection", items: []string{"Beta", "Delta"}, want: "Beta"},
		{title: "My Collection", want: "My Collection"},
		{title: "Recollection", want: "Recollection"},
		{title: "Harbor Watch Collection", state: "rejected", want: "Harbor Watch Collection"},
		{title: "Moon Lantern Collection", state: "applied", want: "Moon Lantern Collection"},
		{title: "Add Gamma to Star Wars Collection", output: "o-star-wars", want: "Add Gamma to Star Wars Collection"},
	} {
		if c.items == nil {
			c.items = plain
		}
		var items []string
		for _, title := range c.items {
			items = append(items, ids[title])
		}
		p, err := tn.CreateProposal(ctx, NewProposal{RunID: run.ID, Type: "series", Title: c.title,
			Target: cmp.Or(c.target, "collection"), ItemIDs: items})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE proposals SET state = ?, output_id = nullif(?, ''), updated_at = created_at + ? WHERE id = ?`,
			cmp.Or(c.state, "staged"), c.output, len(c.state), p.ID); err != nil {
			t.Fatal(err)
		}
		if c.edit != "" {
			*now = now.Add(time.Second)
			if err := tn.EditProposal(ctx, p.ID, ProposalEdit{Title: &c.edit}); err != nil {
				t.Fatal(err)
			}
		}
		checks = append(checks, check{p.ID, c.title, c.want})
	}
	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 59); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range checks {
		if got, err := tn.Proposal(ctx, c.id); err != nil || got.Title != c.want {
			t.Errorf("%q after migrating = %q, %v; want %q", c.title, got.Title, err, c.want)
		}
	}
}
