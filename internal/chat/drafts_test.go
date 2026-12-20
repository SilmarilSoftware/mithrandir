package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// draftSession is additionSession with two drafts in the chat: a new
// collection "Fourth of July" of the first three films, and an addition of
// the fourth film to Westerns.
func draftSession(t *testing.T) (*Session, []store.LibraryItem, func(i int) int) {
	t.Helper()
	s, all := additionSession(t)
	s.Drafts = []SavedDraft{
		{ID: "d-july", Draft: Draft{Title: "Fourth of July", Type: proposals.TypeGenre, Target: proposals.TargetCollection,
			Items: []string{all[0].ID, all[1].ID, all[2].ID}, Explanation: "Fireworks."}},
		{ID: "d-west", Draft: Draft{Title: "Add " + all[3].Title + " to Westerns", Type: proposals.TypePlexCollection,
			Target: proposals.TargetCollection, OutputID: "o-west", Collection: "Westerns", Items: []string{all[3].ID}}},
	}
	return s, all, func(i int) int { return s.Aliases.Alias(all[i].ID) }
}

func TestReviseDraft(t *testing.T) {
	ctx := context.Background()
	s, all, alias := draftSession(t)

	// Films are added and removed by alias; the rest of the draft stays.
	if _, errText := call[map[string]any](t, ReviseDraft(), s, fmt.Sprintf(`{"draft":" fourth OF july ","add":[%d,%d],"remove":[%d]}`, alias(4), alias(1), alias(0))); errText != "" {
		t.Fatalf("revise_draft: %s", errText)
	}
	d := s.drafts[0]
	if d.Replaces != "d-july" || d.Title != "Fourth of July" || d.Explanation != "Fireworks." || d.Type != proposals.TypeGenre ||
		!slices.Equal(d.Items, []string{all[1].ID, all[2].ID, all[4].ID}) {
		t.Errorf("revision = %+v", d)
	}
	s.drafts = nil // as after the round is saved

	// An addition is named by its collection and keeps adding to it.
	d, err := s.Revise(ctx, ReviseInput{Draft: "Westerns", Add: []int{alias(5)}, Explanation: "Two more."})
	if err != nil || d.Replaces != "d-west" || d.OutputID != "o-west" || d.Title != "Add 2 movies to Westerns" || d.Explanation != "Two more." {
		t.Errorf("revised addition = %+v, %v", d, err)
	}
	// A rename keeps the films.
	if d, err := s.Revise(ctx, ReviseInput{Draft: "Fourth of July", Title: "Independence Day"}); err != nil || d.Title != "Independence Day" || len(d.Items) != 3 {
		t.Errorf("renamed = %+v, %v", d, err)
	}

	s.Drafts = append(s.Drafts, SavedDraft{ID: "d-heist", Staged: true, Draft: Draft{Title: "Heists", Target: proposals.TargetCollection}},
		SavedDraft{ID: "d-summer", Draft: Draft{Title: "Summer", Target: proposals.TargetCollection}})
	for _, c := range []struct {
		name string
		in   ReviseInput
		want string
	}{
		{"no such draft", ReviseInput{Draft: "Noir", Add: []int{alias(4)}}, `no draft titled "Noir"`},
		{"in review", ReviseInput{Draft: "Heists", Add: []int{alias(4)}}, "already in review"},
		{"no change", ReviseInput{Draft: "Fourth of July"}, "give movies to add or remove"},
		{"rename an addition", ReviseInput{Draft: "Westerns", Title: "Cowboys"}, "keeps the collection's title"},
		{"too few left", ReviseInput{Draft: "Fourth of July", Remove: []int{alias(0), alias(1)}}, "give 2 to"},
		{"unknown alias", ReviseInput{Draft: "Fourth of July", Remove: []int{999}}, "no item has the alias 999"},
		{"rename onto another draft", ReviseInput{Draft: "Fourth of July", Title: "summer"}, `already has a draft titled "Summer"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := s.Revise(ctx, c.in)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, want it to say %q", err, c.want)
			}
		})
	}
}

// labelCatalog gives every item the label.
type labelCatalog struct {
	Catalog
	label string
}

func (c labelCatalog) Item(ctx context.Context, libraryID, id string) (store.ItemDetail, error) {
	it, err := c.Catalog.Item(ctx, libraryID, id)
	it.Labels = append(it.Labels, c.label)
	return it, err
}

// A draft's title loses a last word Plex already shows, when it is drafted
// and when it is renamed, unless its films' label or studio has the word.
func TestDraftTitlesDropTheWordCollection(t *testing.T) {
	ctx := context.Background()
	s, _, alias := draftSession(t)
	out, errText := call[map[string]any](t, DraftProposal(), s, fmt.Sprintf(`{"title":"Frontier Collection","type":"genre","items":[%d,%d]}`, alias(4), alias(5)))
	if errText != "" || out["title"] != "Frontier" || s.drafts[0].Title != "Frontier" {
		t.Errorf("draft_proposal = %v %q, draft %+v; want it titled Frontier", out, errText, s.drafts)
	}
	if d, err := s.Revise(ctx, ReviseInput{Draft: "Fourth of July", Title: "Fireworks Playlist"}); err != nil || d.Title != "Fireworks" {
		t.Errorf("renamed = %+v, %v; want Fireworks", d, err)
	}
	s.Catalog = labelCatalog{Catalog: s.Catalog, label: "Criterion Collection"}
	if d, err := s.Draft(ctx, DraftInput{Title: "Criterion Collection", Type: "label", Items: []int{alias(6), alias(7)}}); err != nil || d.Title != "Criterion Collection" {
		t.Errorf("label draft = %+v, %v; want the label's own name", d, err)
	}
}

func TestNewDraftsDoNotDuplicateOpenOnes(t *testing.T) {
	s, _, alias := draftSession(t)
	in := fmt.Sprintf(`{"title":"FOURTH of July","type":"genre","items":[%d,%d]}`, alias(4), alias(5))
	if _, errText := call[map[string]any](t, DraftProposal(), s, in); !strings.Contains(errText, `call revise_draft with draft "Fourth of July"`) {
		t.Errorf("a second Fourth of July = %q, want it pointed at revise_draft", errText)
	}
	addition := fmt.Sprintf(`{"collection":"Westerns","items":[%d]}`, alias(5))
	if _, errText := call[map[string]any](t, DraftAddition(), s, addition); !strings.Contains(errText, `revise_draft with draft "Westerns"`) {
		t.Errorf("a second addition to Westerns = %q, want it pointed at revise_draft", errText)
	}
	// Once a draft is in review, a new draft of that title is fine.
	s.Drafts[0].Staged = true
	if _, errText := call[map[string]any](t, DraftProposal(), s, in); errText != "" {
		t.Errorf("a new draft beside one in review = %q", errText)
	}
}

func TestDraftsPrompt(t *testing.T) {
	ctx := context.Background()
	s, all, alias := draftSession(t)
	s.Drafts = append(s.Drafts, SavedDraft{ID: "d-heist", Staged: true, Draft: Draft{Title: "Heists"}})

	got, err := s.DraftsPrompt(ctx)
	if err != nil {
		t.Fatal(err)
	}
	line := func(i int) string { return fmt.Sprintf("%d %s (%d)", alias(i), all[i].Title, all[i].Year) }
	for _, want := range []string{
		"has not sent to review", "call revise_draft",
		fmt.Sprintf(`- "Fourth of July", a new collection, 3 movies: %s; %s; %s`, line(0), line(1), line(2)),
		fmt.Sprintf(`- "Westerns", adding to the existing collection of that title, 1 movie: %s`, line(3)),
		`Drafts already sent to review, which the user edits there: "Heists".`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("drafts part = %q, want it to hold %q", got, want)
		}
	}
	// The newest draft comes first.
	if strings.Index(got, "Westerns") > strings.Index(got, "Fourth of July") {
		t.Errorf("drafts part = %q, want the newest first", got)
	}

	s.ItemTokens = 20
	if got, _ := s.DraftsPrompt(ctx); !strings.Contains(got, "and 3 more") && !strings.Contains(got, "and 2 more") {
		t.Errorf("drafts part on a small budget = %q, want the rest counted", got)
	}
	s.Drafts = nil
	if got, err := s.DraftsPrompt(ctx); got != "" || err != nil {
		t.Errorf("drafts part with no drafts = %q, %v", got, err)
	}
}

func TestListCollectionsNamesTheChatsDrafts(t *testing.T) {
	s, _, _ := draftSession(t)
	got, _ := call[CollectionsResult](t, ListCollections(), s, `{"title":"July"}`)
	if got.Total != 0 || got.Note != "" || !strings.Contains(got.Drafts, `"Fourth of July"`) || !strings.Contains(got.Drafts, "revise_draft") {
		t.Errorf("list_collections July = %+v, want the draft named, not a missing collection", got)
	}
	if got, _ := call[CollectionsResult](t, ListCollections(), s, `{"title":"West"}`); got.Total != 1 || got.Drafts != "" {
		t.Errorf("list_collections West = %+v, want the collection only", got)
	}
}

func TestCurrentDrafts(t *testing.T) {
	raw := func(v map[string]any) json.RawMessage { b, _ := json.Marshal(v); return b }
	saved := []store.ChatDraft{
		{ID: "a", Draft: raw(map[string]any{"title": "July"})},
		{ID: "b", Draft: raw(map[string]any{"title": "July", "replaces": "a"})},
		{ID: "c", Draft: raw(map[string]any{"title": "Heists"}), ProposalID: "p1"},
	}
	if r := Replaced(saved); len(r) != 1 || !r["a"] {
		t.Errorf("Replaced = %v, want a", r)
	}
	got := CurrentDrafts(saved)
	if len(got) != 2 || got[0].ID != "b" || got[0].Draft.Replaces != "a" || got[1].ID != "c" || !got[1].Staged {
		t.Errorf("CurrentDrafts = %+v, want b then c in review", got)
	}
	// A revision that was deleted makes the draft before it current again.
	if got := CurrentDrafts(append(saved[:1:1], saved[2])); len(got) != 2 || got[0].ID != "a" {
		t.Errorf("CurrentDrafts without the revision = %+v, want a back", got)
	}
}

func TestDraftsInOneRoundDoNotDuplicate(t *testing.T) {
	s, _, alias := draftSession(t)
	in := fmt.Sprintf(`{"title":"Summer","type":"genre","items":[%d,%d]}`, alias(4), alias(5))
	if _, errText := call[map[string]any](t, DraftProposal(), s, in); errText != "" {
		t.Fatalf("first Summer: %s", errText)
	}
	if _, errText := call[map[string]any](t, DraftProposal(), s, in); !strings.Contains(errText, `already has a draft titled "Summer"`) {
		t.Errorf("a second Summer in the same round = %q, want refused", errText)
	}
	revise := fmt.Sprintf(`{"draft":"Fourth of July","add":[%d]}`, alias(4))
	if _, errText := call[map[string]any](t, ReviseDraft(), s, revise); errText != "" {
		t.Fatalf("first revision: %s", errText)
	}
	if _, errText := call[map[string]any](t, ReviseDraft(), s, revise); !strings.Contains(errText, "already changed in this step") {
		t.Errorf("a second revision in the same round = %q, want refused", errText)
	}
	if len(s.drafts) != 2 {
		t.Errorf("pending drafts = %+v, want one Summer and one revision", s.drafts)
	}
}
