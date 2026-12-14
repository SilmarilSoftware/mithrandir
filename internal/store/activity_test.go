package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// activityLine is an entry as a test compares it: kind, automatic, title,
// and the films it added (+) and removed (-).
func activityLine(a Activity) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", a.Kind, a.Title)
	if a.Automatic {
		b.WriteString(" auto")
	}
	if a.Reason != "" {
		b.WriteString(" " + a.Reason)
	}
	for _, f := range a.Films.Added {
		b.WriteString(" +" + f.Title)
	}
	for _, f := range a.Films.Removed {
		b.WriteString(" -" + f.Title)
	}
	return b.String()
}

// everywhere is a first page of up to limit of tn's changes in every one of
// its libraries.
func everywhere(t *testing.T, tn *Tenant, limit int) ActivityPage {
	t.Helper()
	libs, err := tn.Libraries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := ActivityPage{Limit: limit}
	for _, l := range libs {
		p.Libraries = append(p.Libraries, l.ID)
	}
	p.CollectionLibraries = p.Libraries
	return p
}

func activityLines(t *testing.T, tn *Tenant) []string {
	t.Helper()
	list, err := tn.Activity(context.Background(), everywhere(t, tn, 100))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := len(list) - 1; i >= 0; i-- {
		out = append(out, activityLine(list[i]))
	}
	return out
}

// Every change to a collection, by the person or by Mithrandir, is one
// entry with the films it added and removed; changes that change nothing
// leave none.
func TestActivityRecordsEachChangeToACollection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	syncAll(t, tn, lib.ID, "sync-1",
		CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha", Year: 1990},
		CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"},
		CatalogItem{RatingKey: "12", MediaType: "movie", Title: "Gamma"},
		CatalogItem{RatingKey: "13", MediaType: "movie", Title: "Delta"},
	)
	items, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	id := map[string]string{}
	for _, it := range items {
		id[it.Title] = it.ID
	}
	tick := func() { *now = now.Add(time.Minute) }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// A proposal makes the collection.
	p := mustProposal(t, tn, lib.ID, "collection", "approved", []string{id["Alpha"], id["Beta"]})
	must(tn.SetProposalState(ctx, p.ID, "approved", "applying"))
	must(tn.RecordApplyResult(ctx, p.ID, "70"))
	must(tn.FinishApply(ctx, p.ID))
	outs, err := tn.ManagedOutputs(ctx)
	must(err)
	o := outs[0]

	tick()
	_, err = tn.SetAutoApply(ctx, o.ID, true)
	must(err)
	_, err = tn.SetAutoApply(ctx, o.ID, true) // already on: no entry
	must(err)
	tick()
	_, err = tn.RecordAutoAddition(ctx, o.ID, id["Gamma"])
	must(err)

	// An edit takes Alpha out; an edit to the same films changes nothing.
	tick()
	_, err = tn.StartOutputEdit(ctx, o.ID, []string{id["Beta"], id["Gamma"]}, testUpdateJob)
	must(err)
	must(tn.FinishOutputEdit(ctx, o.ID))
	must(tn.FinishOutputResync(ctx, o.ID, true)) // a stamp writes no entry

	tick()
	must(tn.PlanOutputResync(ctx, o.ID, FilmChange{Added: []Film{{Title: "Beta", Key: "11"}}, Removed: []Film{{Title: "Zeta", Key: "99"}}}))
	must(tn.FinishOutputResync(ctx, o.ID, true))
	tick()
	_, err = tn.ReplaceOutputItems(ctx, o.ID, []string{"12", "13"})
	must(err)

	// An add proposal adds Alpha back.
	tick()
	add := mustProposal(t, tn, lib.ID, "collection", "approved", []string{id["Alpha"]})
	if _, err := s.db.Exec(`UPDATE proposals SET output_id = ? WHERE id = ?`, o.ID, add.ID); err != nil {
		t.Fatal(err)
	}
	must(tn.FinishAddProposal(ctx, add.ID))

	tick()
	must(tn.TurnOffAutoApply(ctx, o.ID, AutoApplyOffDrifted))
	must(tn.TurnOffAutoApply(ctx, o.ID, AutoApplyOffMissing)) // already off: no entry
	tick()
	_, err = tn.SetAutoApply(ctx, o.ID, true)
	must(err)
	tick()
	_, err = tn.SetAutoApply(ctx, o.ID, false)
	must(err)
	tick()
	must(tn.MarkOutputDeleted(ctx, o.ID))

	want := []string{
		"created P +Alpha +Beta",
		"auto_apply_on P",
		"auto_added P auto +Gamma",
		"edited P -Alpha",
		"synced_to_plex P +Beta -Zeta",
		"synced_from_plex P +Delta -Beta",
		"added P +Alpha",
		"auto_apply_off P auto drifted",
		"auto_apply_on P",
		"auto_apply_off P",
		"deleted P",
	}
	if got := activityLines(t, tn); !reflect.DeepEqual(got, want) {
		t.Errorf("activity =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := activityLines(t, other); len(got) != 0 {
		t.Errorf("another user's activity = %v, want none", got)
	}

	// Once the collection is deleted, no entry links to it, and its auto
	// addition can no longer be undone.
	list, err := tn.Activity(ctx, everywhere(t, tn, 100))
	must(err)
	for _, a := range list {
		if a.OutputID != "" || a.Undoable {
			t.Errorf("%s after the delete: output %q, undoable %v; want neither", a.Kind, a.OutputID, a.Undoable)
		}
		if a.Kind == ActivityCreated && (a.Added != 2 || a.Films.Added[0].Year != 1990 || a.LibraryID != lib.ID || a.Target != "collection") {
			t.Errorf("created = %+v, want 2 films in Movies", a)
		}
	}
}

// An auto addition can be undone from its entry until someone undoes it.
func TestActivityTracksUndoingAnAutoAddition(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, err := tn.SaveLibrary(ctx, mustConnection(t, tn, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	syncAll(t, tn, lib.ID, "sync-1",
		CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha"},
		CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"},
	)
	o, err := tn.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: "70", Title: "Westerns", ItemRatingKeys: []string{"10"}})
	if err != nil {
		t.Fatal(err)
	}
	items, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tn.RecordAutoAddition(ctx, o.ID, items[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	entry := func() Activity {
		t.Helper()
		list, err := tn.Activity(ctx, everywhere(t, tn, 1))
		if err != nil || len(list) != 1 {
			t.Fatalf("Activity = %v, %v", list, err)
		}
		return list[0]
	}
	if e := entry(); e.AutoAdditionID != a.ID || !e.Undoable || e.Undone || e.OutputID != o.ID {
		t.Errorf("entry = %+v, want undoable addition %s of %s", e, a.ID, o.ID)
	}
	if err := tn.MarkAutoAdditionUndone(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if e := entry(); e.Undoable || !e.Undone {
		t.Errorf("entry after undo = %+v, want undone", e)
	}
	if got := activityLines(t, tn); !reflect.DeepEqual(got, []string{"adopted Westerns +Alpha", "auto_added Westerns auto +Beta"}) {
		t.Errorf("activity = %v", got)
	}
}

// Entries come newest first a page at a time, and name at most
// MaxActivityFilms of each side while counting all of them.
func TestActivityPagesAndCapsFilmNames(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, err := tn.SaveLibrary(ctx, mustConnection(t, tn, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	var films []CatalogItem
	var keys []string
	for i := range MaxActivityFilms + 2 {
		key := fmt.Sprint(100 + i)
		films = append(films, CatalogItem{RatingKey: key, MediaType: "movie", Title: "Film " + key})
		keys = append(keys, key)
	}
	syncAll(t, tn, lib.ID, "sync-1", films...)
	for i := range 3 {
		if i > 0 {
			*now = now.Add(time.Minute)
		}
		_, err := tn.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "playlist", RatingKey: fmt.Sprint(i), Title: fmt.Sprint("List ", i), ItemRatingKeys: keys})
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err := tn.Activity(ctx, everywhere(t, tn, 2))
	if err != nil || len(first) != 2 || first[0].Title != "List 2" || first[1].Title != "List 1" {
		t.Fatalf("first page = %+v, %v; want List 2 then List 1", first, err)
	}
	if a := first[0]; a.Added != MaxActivityFilms+2 || len(a.Films.Added) != MaxActivityFilms || a.Target != "playlist" {
		t.Errorf("entry counts %d films and names %d, want %d and %d", a.Added, len(a.Films.Added), MaxActivityFilms+2, MaxActivityFilms)
	}
	next := everywhere(t, tn, 2)
	next.BeforeAt, next.BeforeID = first[1].At, first[1].ID
	rest, err := tn.Activity(ctx, next)
	if err != nil || len(rest) != 1 || rest[0].Title != "List 0" {
		t.Errorf("next page = %+v, %v; want only List 0", rest, err)
	}
}

// A page lists only the libraries asked for, and collection changes only
// in those asked for collections, before it counts to its limit: hidden
// changes never leave a page short.
func TestActivityListsOnlyTheLibrariesAsked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	lib := map[string]string{}
	for _, name := range []string{"A", "B"} {
		l, err := tn.SaveLibrary(ctx, conn.ID, name, name, "movie", true)
		if err != nil {
			t.Fatal(err)
		}
		syncAll(t, tn, l.ID, "sync-"+name, CatalogItem{RatingKey: name + "1", MediaType: "movie", Title: "Film " + name})
		lib[name] = l.ID
	}
	for i, a := range []Adoption{
		{LibraryID: lib["A"], Kind: "playlist", RatingKey: "p", Title: "A playlist", ItemRatingKeys: []string{"A1"}},
		{LibraryID: lib["B"], Kind: "collection", RatingKey: "b", Title: "B collection", ItemRatingKeys: []string{"B1"}},
		{LibraryID: lib["A"], Kind: "collection", RatingKey: "a1", Title: "A collection 1", ItemRatingKeys: []string{"A1"}},
		{LibraryID: lib["A"], Kind: "collection", RatingKey: "a2", Title: "A collection 2", ItemRatingKeys: []string{"A1"}},
	} {
		*now = now.Add(time.Duration(i) * time.Minute)
		if _, err := tn.AdoptOutput(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	titles := func(p ActivityPage) []string {
		t.Helper()
		list, err := tn.Activity(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, a := range list {
			out = append(out, a.Title)
		}
		return out
	}
	for _, tc := range []struct {
		name string
		page ActivityPage
		want []string
	}{
		{"playlists only in A", ActivityPage{Libraries: []string{lib["A"]}, Limit: 1}, []string{"A playlist"}},
		{"collections only in B", ActivityPage{Libraries: []string{lib["A"], lib["B"]}, CollectionLibraries: []string{lib["B"]}, Limit: 5}, []string{"B collection", "A playlist"}},
		{"no libraries", ActivityPage{Limit: 5}, []string{}},
	} {
		if got := titles(tc.page); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A Sync to Plex keeps the films it writes until it finishes, so every
// attempt's writes land in one entry, even when an attempt failed part way
// or its entry could not be saved. Films a change since took out of the
// record, or put in, are not recorded as written. Sync from Plex drops them.
func TestActivityKeepsAResyncsFilmsUntilItFinishes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	lib, err := tn.SaveLibrary(ctx, mustConnection(t, tn, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	syncAll(t, tn, lib.ID, "sync-1",
		CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha"},
		CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"},
		CatalogItem{RatingKey: "12", MediaType: "movie", Title: "Gamma"},
		CatalogItem{RatingKey: "13", MediaType: "movie", Title: "Twin"},
		CatalogItem{RatingKey: "14", MediaType: "movie", Title: "Twin"},
		CatalogItem{RatingKey: "15", MediaType: "movie", Title: "Zeta"},
	)
	o, err := tn.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: "70", Title: "Westerns", ItemRatingKeys: []string{"10", "11", "12", "13", "14"}})
	if err != nil {
		t.Fatal(err)
	}
	items, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	id := map[string]string{}
	for _, it := range items {
		id[it.RatingKey] = it.ID
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	film := func(title, key string) []Film { return []Film{{Title: title, Key: key}} }
	alpha, beta, gamma, zeta := film("Alpha", "10"), film("Beta", "11"), film("Gamma", "12"), film("Zeta", "15")

	// The first attempt plans Beta back in and Zeta out, then fails part
	// way; the retry finds only Zeta left to take out.
	must(tn.PlanOutputResync(ctx, o.ID, FilmChange{Added: beta, Removed: zeta}))
	must(tn.PlanOutputResync(ctx, o.ID, FilmChange{Removed: zeta}))
	*now = now.Add(time.Minute)
	must(tn.FinishOutputResync(ctx, o.ID, true))
	must(tn.FinishOutputResync(ctx, o.ID, true)) // nothing waits any more

	// Two films with one title are two films; a retry names them again.
	twins := []Film{{Title: "Twin", Key: "13"}, {Title: "Twin", Key: "14"}}
	must(tn.PlanOutputResync(ctx, o.ID, FilmChange{Added: twins}))
	must(tn.PlanOutputResync(ctx, o.ID, FilmChange{Added: twins[1:]}))
	*now = now.Add(time.Minute)
	must(tn.FinishOutputResync(ctx, o.ID, true))
	if list, err := tn.Activity(ctx, everywhere(t, tn, 1)); err != nil || list[0].Added != 2 || len(list[0].Films.Added) != 2 || list[0].Films.Added[1].Key != "" {
		t.Errorf("twins entry = %+v, %v; want both films, without their keys", list, err)
	}

	// An entry that cannot be saved leaves the films waiting.
	must(tn.PlanOutputResync(ctx, o.ID, FilmChange{Added: gamma}))
	if _, err := s.db.Exec(`CREATE TRIGGER no_activity BEFORE INSERT ON activity_log BEGIN SELECT RAISE(ABORT, 'no activity'); END`); err != nil {
		t.Fatal(err)
	}
	if err := tn.FinishOutputResync(ctx, o.ID, true); err == nil {
		t.Fatal("FinishOutputResync with no entry saved succeeded, want an error")
	}
	if _, err := s.db.Exec(`DROP TRIGGER no_activity`); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	must(tn.FinishOutputResync(ctx, o.ID, false))

	// An attempt plans Alpha and Beta back in and Zeta out, and fails; an
	// edit then takes Alpha out and puts Zeta in. Only Beta still holds
	// when a later attempt finishes, even one that writes nothing.
	must(tn.PlanOutputResync(ctx, o.ID, FilmChange{Added: append(alpha, beta...), Removed: zeta}))
	*now = now.Add(time.Minute)
	_, err = tn.StartOutputEdit(ctx, o.ID, []string{id["11"], id["12"], id["13"], id["14"], id["15"]}, testUpdateJob)
	must(err)
	must(tn.FinishOutputEdit(ctx, o.ID))
	*now = now.Add(time.Minute)
	must(tn.FinishOutputResync(ctx, o.ID, false))

	// With none still holding (Alpha is no longer recorded), there is no
	// entry.
	must(tn.PlanOutputResync(ctx, o.ID, FilmChange{Added: alpha}))
	must(tn.FinishOutputResync(ctx, o.ID, false))

	// Sync from Plex makes Plex's films the record: nothing waits.
	must(tn.PlanOutputResync(ctx, o.ID, FilmChange{Added: beta}))
	if _, err := tn.ReplaceOutputItems(ctx, o.ID, []string{"11", "12", "13", "14", "15"}); err != nil {
		t.Fatal(err)
	}
	must(tn.FinishOutputResync(ctx, o.ID, true))

	want := []string{
		"adopted Westerns +Alpha +Beta +Gamma +Twin +Twin",
		"synced_to_plex Westerns +Beta -Zeta",
		"synced_to_plex Westerns +Twin +Twin",
		"synced_to_plex Westerns +Gamma",
		"edited Westerns +Zeta -Alpha",
		"synced_to_plex Westerns +Beta",
	}
	if got := activityLines(t, tn); !reflect.DeepEqual(got, want) {
		t.Errorf("activity =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if err := other.PlanOutputResync(ctx, o.ID, FilmChange{Added: beta}); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's plan = %v, want ErrNotFound", err)
	}
	if _, err := s.db.Exec(`UPDATE managed_outputs SET resync_films = '{"added": "Beta"}'`); err != nil {
		t.Fatal(err)
	}
	if err := tn.PlanOutputResync(ctx, o.ID, FilmChange{Added: beta}); err == nil {
		t.Error("a plan over unreadable waiting films succeeded, want an error")
	}
}

// A change whose entry cannot be saved does not happen: the change and its
// entry are one transaction.
func TestActivityThatCannotBeSavedUndoesTheChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	syncAll(t, tn, lib.ID, "sync-1",
		CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha"},
		CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"},
	)
	items, err := tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	o, err := tn.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: "70", Title: "Westerns", ItemRatingKeys: []string{"10"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tn.SetAutoApply(ctx, o.ID, true); err != nil {
		t.Fatal(err)
	}
	apply := mustProposal(t, tn, lib.ID, "collection", "approved", []string{items[0].ID})
	if err := tn.SetProposalState(ctx, apply.ID, "approved", "applying"); err != nil {
		t.Fatal(err)
	}
	if err := tn.RecordApplyResult(ctx, apply.ID, "71"); err != nil {
		t.Fatal(err)
	}
	add := mustProposal(t, tn, lib.ID, "collection", "approved", []string{items[1].ID})
	if _, err := s.db.Exec(`UPDATE proposals SET output_id = ? WHERE id = ?`, o.ID, add.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.StartOutputEdit(ctx, o.ID, []string{items[1].ID}, testUpdateJob); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER no_activity BEFORE INSERT ON activity_log BEGIN SELECT RAISE(ABORT, 'no activity'); END`); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		change func() error
	}{
		{"applying a proposal", func() error { return tn.FinishApply(ctx, apply.ID) }},
		{"an add proposal", func() error { return tn.FinishAddProposal(ctx, add.ID) }},
		{"an edit", func() error { return tn.FinishOutputEdit(ctx, o.ID) }},
		{"an auto addition", func() error { _, err := tn.RecordAutoAddition(ctx, o.ID, items[1].ID); return err }},
		{"turning auto-apply off", func() error { _, err := tn.SetAutoApply(ctx, o.ID, false); return err }},
		{"the rule turning itself off", func() error { return tn.TurnOffAutoApply(ctx, o.ID, AutoApplyOffDrifted) }},
		{"losing the server", func() error { return tn.TurnOffConnectionAutoApply(ctx, conn.ID, AutoApplyOffLostAccess) }},
		{"a delete", func() error { return tn.MarkOutputDeleted(ctx, o.ID) }},
	} {
		if err := tc.change(); err == nil || !strings.Contains(err.Error(), "no activity") {
			t.Errorf("%s = %v, want the entry's error", tc.name, err)
		}
	}
	outs, err := tn.ManagedOutputs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(outs) != 1 || !outs[0].AutoApply {
		t.Fatalf("outputs = %+v, want only Westerns with auto-apply on", outs)
	}
	got, err := tn.ManagedOutputItems(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Alpha" {
		t.Errorf("Westerns holds %+v, want only Alpha", got)
	}
	if additions, err := tn.AutoAdditions(ctx, 10); err != nil || len(additions) != 0 {
		t.Errorf("auto additions = %v, %v; want none", additions, err)
	}

	// An entry whose films cannot be read is an error, not a blank row.
	if _, err := s.db.Exec(`UPDATE activity_log SET films = '{"added": "Alpha"}'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.Activity(ctx, everywhere(t, tn, 10)); err == nil {
		t.Error("Activity with unreadable films succeeded, want an error")
	}
}
