package chat

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// outputCatalog is the shared fixture library with managed outputs of the
// test's own, so no test writes to the shared store.
type outputCatalog struct {
	Catalog
	outs  []store.ManagedOutput
	items map[string][]store.ProposalItem
}

func (c outputCatalog) LibraryManagedOutputs(_ context.Context, libraryID string) ([]store.ManagedOutput, error) {
	var out []store.ManagedOutput
	for _, o := range c.outs {
		if o.LibraryID == libraryID {
			out = append(out, o)
		}
	}
	return out, nil
}

func (c outputCatalog) ManagedOutputItems(_ context.Context, id string) ([]store.ProposalItem, error) {
	return c.items[id], nil
}

// additionSession is an owner's session on library a, whose managed outputs
// are a collection "Westerns" holding the library's first two items, an
// empty collection "Space" and a playlist "Late night".
func additionSession(t *testing.T) (*Session, []store.LibraryItem) {
	t.Helper()
	a, _, _ := fixture(t)
	all, err := a.tn.LibraryItems(context.Background(), a.lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(all, func(x, y store.LibraryItem) int { return strings.Compare(x.Title, y.Title) })
	cat := outputCatalog{Catalog: a.tn, outs: []store.ManagedOutput{
		{ID: "o-west", LibraryID: a.lib.ID, Kind: "collection", Title: "Westerns"},
		{ID: "o-space", LibraryID: a.lib.ID, Kind: "collection", Title: "Space"},
		{ID: "o-late", LibraryID: a.lib.ID, Kind: "playlist", Title: "Late night"},
		{ID: "o-other", LibraryID: "another-library", Kind: "collection", Title: "Elsewhere"},
	}, items: map[string][]store.ProposalItem{
		"o-west": {{ID: all[0].ID, Title: all[0].Title, Year: all[0].Year}, {ID: all[1].ID, Title: all[1].Title, Year: all[1].Year}},
	}}
	s := NewSession(cat, a.lib.ID, 8192, nil)
	s.Owner = true
	return s, all
}

func TestListCollections(t *testing.T) {
	s, all := additionSession(t)
	tool := ListCollections()

	got, errText := call[CollectionsResult](t, tool, s, `{}`)
	want := fmt.Sprintf("Westerns | 2 films | e.g. %s (%d), %s (%d)\nSpace | 0 films", all[0].Title, all[0].Year, all[1].Title, all[1].Year)
	if errText != "" || got.Total != 2 || got.Collections != want || got.Note != "" {
		t.Errorf("list_collections = %+v %q, want the two collections of this library, no playlist:\n%s", got, errText, want)
	}

	got, _ = call[CollectionsResult](t, tool, s, `{"title":" WEST "}`)
	if got.Total != 1 || !strings.HasPrefix(got.Collections, "Westerns |") {
		t.Errorf("list_collections narrowed = %+v, want Westerns only", got)
	}
	if got, _ = call[CollectionsResult](t, tool, s, `{"title":"Noir"}`); got.Total != 0 || got.Note == "" {
		t.Errorf("list_collections with no match = %+v, want a note", got)
	}
}

func TestListCollectionsCapsTheList(t *testing.T) {
	s, _ := additionSession(t)
	cat := s.Catalog.(outputCatalog)
	cat.outs = nil
	for i := range maxListCollections + 5 {
		cat.outs = append(cat.outs, store.ManagedOutput{ID: fmt.Sprint(i), LibraryID: s.LibraryID, Kind: "collection", Title: fmt.Sprintf("C%d", i)})
	}
	s.Catalog = cat
	got, _ := call[CollectionsResult](t, ListCollections(), s, `{}`)
	if n := len(strings.Split(got.Collections, "\n")); got.Total != maxListCollections+5 || n != maxListCollections || got.Note == "" {
		t.Errorf("list_collections = %d of %d lines, note %q; want %d with a note", n, got.Total, got.Note, maxListCollections)
	}
}

func TestDraftAddition(t *testing.T) {
	s, all := additionSession(t)
	alias := func(i int) int { return s.Aliases.Alias(all[i].ID) }
	in := func(collection string, items ...int) string {
		return fmt.Sprintf(`{"collection":%q,"items":%s,"explanation":" They fit. "}`, collection, strings.ReplaceAll(fmt.Sprint(items), " ", ","))
	}

	tool := DraftAddition()
	// Films already in it, and repeats, are left out; the title is matched
	// ignoring case.
	if _, errText := call[map[string]any](t, tool, s, in("westerns", alias(0), alias(2), alias(3), alias(2))); errText != "" {
		t.Fatalf("draft_addition: %s", errText)
	}
	if len(s.drafts) != 1 {
		t.Fatalf("drafts = %v, want one", s.drafts)
	}
	d := s.drafts[0]
	if d.OutputID != "o-west" || d.Collection != "Westerns" || d.Title != "Add 2 films to Westerns" || d.Explanation != "They fit." ||
		d.Type != proposals.TypePlexCollection || d.Target != proposals.TargetCollection || !slices.Equal(d.Items, []string{all[2].ID, all[3].ID}) {
		t.Errorf("draft = %+v", d)
	}
	if d, err := s.DraftAddition(context.Background(), AdditionInput{Collection: "Space", Items: []int{alias(4)}}); err != nil ||
		d.Title != "Add "+all[4].Title+" to Space" {
		t.Errorf("one film = %+v %v, want it named in the title", d, err)
	}

	for _, c := range []struct{ name, input, want string }{
		{"all held", in("Westerns", alias(0), alias(1)), "already in Westerns"},
		{"unknown collection", in("Noir", alias(2)), "no collection titled"},
		{"a playlist", in("Late night", alias(2)), "no collection titled"},
		{"another library's", in("Elsewhere", alias(2)), "no collection titled"},
		{"no title", in(" ", alias(2)), "give the title"},
		{"no items", in("Westerns"), "give 1 to"},
		{"unknown alias", in("Westerns", 999), "no item has the alias 999"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, errText := call[map[string]any](t, tool, s, c.input); !strings.Contains(errText, c.want) {
				t.Errorf("error = %q, want it to say %q", errText, c.want)
			}
		})
	}

	s.Owner = false
	if _, err := s.DraftAddition(context.Background(), AdditionInput{Collection: "Space", Items: []int{alias(4)}}); err == nil {
		t.Error("a shared user drafted an addition")
	}
}

func TestDraftAdditionRefusesItemsOfAnotherLibrary(t *testing.T) {
	s, _ := additionSession(t)
	_, b, _ := fixture(t)
	other, err := b.tn.LibraryItems(context.Background(), b.lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	n := s.Aliases.Alias(other[0].ID)
	if _, err := s.DraftAddition(context.Background(), AdditionInput{Collection: "Space", Items: []int{n}}); err == nil ||
		!strings.Contains(err.Error(), "not in this library") {
		t.Errorf("draft with another library's item = %v, want refused", err)
	}
}
