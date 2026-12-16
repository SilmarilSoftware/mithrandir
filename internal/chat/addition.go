package chat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// AdditionPromptFor is added to the system prompt of a user who may add to
// the library's collections, the server owner, in the words of its kind.
func AdditionPromptFor(k media.Kind) string {
	return `The library already has collections. When the user asks to add ` + k.Many + ` to one of them, call list_collections to find it and draft_addition with its title, instead of drafting a new collection.
If ` + k.Many + ` might also suit an existing collection the user has not named, suggest it and ask the user before you call draft_addition.`
}

// AdditionPrompt is the addition prompt of a film library.
var AdditionPrompt = AdditionPromptFor(media.Movie)

// maxListCollections is the most collections one list_collections call
// shows; sampleFilms is how many of each collection's films it names.
const (
	maxListCollections = 50
	sampleFilms        = 3
)

const additionToolName = "draft_addition"

// seedFilms is how many of a seed output's films its prompt shows as cards.
const seedFilms = 8

// CollectionTools are the tools that add to the library's existing managed
// collections. Only the server owner gets them, as only the owner may
// change a collection.
func CollectionTools() []Tool { return []Tool{ListCollections(), DraftAddition()} }

// CollectionsInput is the input of list_collections.
type CollectionsInput struct {
	Title string `json:"title,omitempty" jsonschema_description:"Part of a collection's title, to narrow the list"`
}

// CollectionsResult is the output of list_collections: one collection per
// line, its title, film count and a few of its films. Total is how many
// matched; Note says when not all of them are shown.
type CollectionsResult struct {
	Total       int    `json:"total"`
	Collections string `json:"collections"`
	Note        string `json:"note,omitempty"`
	// Drafts names the chat's open drafts of new collections whose titles
	// match, which are not collections yet.
	Drafts string `json:"drafts,omitempty"`
}

// draftsNamed says which of the chat's open drafts of new collections have
// a title containing q (any, for an empty q), or nothing if none do.
func (s *Session) draftsNamed(q string) string {
	var names []string
	for _, o := range s.Drafts {
		if !o.Staged && o.Draft.OutputID == "" && o.Draft.Target == proposals.TargetCollection &&
			strings.Contains(strings.ToLower(o.Draft.Title), q) {
			names = append(names, fmt.Sprintf("%q", o.Draft.Title))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "Drafts in this chat, not collections yet: " + strings.Join(names, ", ") + ". To add " + s.Kind.Many + " to one, call revise_draft with its title."
}

// ListCollections lists the collections Mithrandir manages in the library.
func ListCollections() Tool {
	return Define("list_collections",
		"List the library's existing collections that items can be added to, one per line: title, number of items and a few of its items. "+
			"Pass part of a title to narrow it. Use filter_library with collection set to the title to see all its items.",
		listCollections)
}

func listCollections(ctx context.Context, s *Session, in CollectionsInput) (any, error) {
	cols, err := s.collections(ctx)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(in.Title))
	var lines []string
	total, cost := 0, 0
	for _, o := range cols {
		if q != "" && !strings.Contains(strings.ToLower(o.Title), q) {
			continue
		}
		total++
		if len(lines) == maxListCollections {
			continue
		}
		items, err := s.Catalog.ManagedOutputItems(ctx, o.ID)
		if err != nil {
			return nil, err
		}
		line := s.collectionLine(o.Title, items)
		if c := candidates.EstimateTokens(line + "\n"); cost+c <= s.ItemTokens {
			lines = append(lines, line)
			cost += c
		}
	}
	out := CollectionsResult{Total: total, Collections: strings.Join(lines, "\n"), Drafts: s.draftsNamed(q)}
	switch {
	case total == 0 && out.Drafts != "":
	case total == 0 && q != "":
		out.Note = "No collection's title contains that; call list_collections without a title to see them all."
	case total == 0:
		out.Note = "This library has no collections to add to yet; draft_proposal makes a new one."
	case len(lines) < total:
		out.Note = fmt.Sprintf("Showing %d of %d; pass part of a title to narrow the list.", len(lines), total)
	}
	return out, nil
}

// collectionLine renders a collection as list_collections shows it:
//
//	Kung Fu | 12 films | e.g. Enter the Dragon (1973), Fist of Legend (1994), Ip Man (2008)
func (s *Session) collectionLine(title string, items []store.ProposalItem) string {
	f := []string{title, s.Kind.Count(len(items))}
	if len(items) > 0 {
		sample := make([]string, 0, sampleFilms)
		for _, it := range items[:min(sampleFilms, len(items))] {
			sample = append(sample, candidates.TitleLine(it.Title, it.Year, 0))
		}
		f = append(f, "e.g. "+strings.Join(sample, ", "))
	}
	return strings.Join(f, " | ")
}

// collections returns the library's live managed collections, newest first.
func (s *Session) collections(ctx context.Context) ([]store.ManagedOutput, error) {
	outs, err := s.Catalog.LibraryManagedOutputs(ctx, s.LibraryID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(outs, func(o store.ManagedOutput) bool { return o.Kind != string(proposals.TargetCollection) }), nil
}

// AdditionInput is the input of draft_addition.
type AdditionInput struct {
	Collection  string `json:"collection" jsonschema_description:"The title of an existing collection, from list_collections"`
	Items       []int  `json:"items" jsonschema_description:"Aliases of the items to add, from earlier results"`
	Explanation string `json:"explanation" jsonschema_description:"One or two sentences on why the items belong in the collection"`
}

// DraftAddition checks a draft that adds films to an existing collection
// and keeps it for the turn to save. It stages nothing.
func DraftAddition() Tool {
	return Define(additionToolName,
		"Draft adding items to one of the library's existing collections, for the user to review. Items already in it are left out. "+
			"Call it only for a collection the user named or agreed to. Nothing changes until the user stages and approves it.",
		func(ctx context.Context, s *Session, in AdditionInput) (any, error) {
			d, err := s.DraftAddition(ctx, in)
			if err == nil {
				err = s.checkNew(d)
			}
			if err != nil {
				return nil, err
			}
			s.drafts = append(s.drafts, d)
			return map[string]any{"drafted": true, "items": len(d.Items)}, nil
		})
}

// DraftAddition checks a draft_addition input: the collection must be a
// live managed collection of the session's library, named by its title
// (ignoring case), and its aliases items of the library. Films the
// collection already holds are dropped. Its errors are written for the
// model.
func (s *Session) DraftAddition(ctx context.Context, in AdditionInput) (Draft, error) {
	if !s.Owner {
		return Draft{}, errors.New("only the server owner can add to collections")
	}
	if len(in.Items) == 0 || len(in.Items) > maxDraftItems {
		return Draft{}, fmt.Errorf("give 1 to %d item aliases, not %d", maxDraftItems, len(in.Items))
	}
	o, err := s.collectionTitled(ctx, in.Collection)
	if err != nil {
		return Draft{}, err
	}
	held, err := s.Catalog.ManagedOutputItems(ctx, o.ID)
	if err != nil {
		return Draft{}, err
	}
	d := Draft{Type: proposals.TypePlexCollection, Target: proposals.TargetCollection, OutputID: o.ID, Collection: o.Title,
		Explanation: strings.TrimSpace(in.Explanation)}
	var first string
	for _, alias := range in.Items {
		id, ok := s.Aliases.ID(alias)
		if !ok {
			return Draft{}, fmt.Errorf("no item has the alias %d", alias)
		}
		it, err := s.Catalog.Item(ctx, s.LibraryID, id)
		if errors.Is(err, store.ErrNotFound) {
			return Draft{}, fmt.Errorf("item %d is not in this library", alias)
		} else if err != nil {
			return Draft{}, err
		}
		if slices.Contains(d.Items, id) || slices.ContainsFunc(held, func(h store.ProposalItem) bool { return h.ID == id }) {
			continue
		}
		if first == "" {
			first = it.Title
		}
		d.Items = append(d.Items, id)
	}
	if len(d.Items) == 0 {
		return Draft{}, fmt.Errorf("every one of these %s is already in %s", s.Kind.Many, o.Title)
	}
	what := first
	if len(d.Items) > 1 {
		what = s.Kind.Count(len(d.Items))
	}
	d.Title = fmt.Sprintf("Add %s to %s", what, o.Title)
	if utf8.RuneCountInString(d.Title) > 200 {
		d.Title = string([]rune(d.Title)[:197]) + "..."
	}
	return d, nil
}

// collectionTitled finds the library's managed collection with a title,
// ignoring case and outer spaces, or with that ID.
func (s *Session) collectionTitled(ctx context.Context, title string) (store.ManagedOutput, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return store.ManagedOutput{}, errors.New("give the title of the collection to add to")
	}
	cols, err := s.collections(ctx)
	if err != nil {
		return store.ManagedOutput{}, err
	}
	// A mention names a collection by ID when another shares its title.
	if i := slices.IndexFunc(cols, func(o store.ManagedOutput) bool { return o.ID == title }); i >= 0 {
		return cols[i], nil
	}
	var found []store.ManagedOutput
	for _, o := range cols {
		if strings.EqualFold(strings.TrimSpace(o.Title), title) {
			found = append(found, o)
		}
	}
	switch len(found) {
	case 0:
		return store.ManagedOutput{}, fmt.Errorf("this library has no collection titled %q; call list_collections to see them", title)
	case 1:
		return found[0], nil
	default:
		return store.ManagedOutput{}, fmt.Errorf("%d collections are titled %q; the user can rename one in Plex", len(found), title)
	}
}

// OutputSeed is the system prompt's part for a conversation started from
// one of the library's managed outputs: what it is, how many films it has
// and the cards of its first films, with aliases handed out, as many as fit
// the item budget up to eight. For a collection it says to add to it with
// draft_addition. It is empty for an output that is gone, in another
// library, or a collection of a user who is not the server owner.
func (s *Session) OutputSeed(ctx context.Context, outputID string) (string, error) {
	outs, err := s.Catalog.LibraryManagedOutputs(ctx, s.LibraryID)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(outs, func(o store.ManagedOutput) bool { return o.ID == outputID })
	if i < 0 {
		return "", nil
	}
	o := outs[i]
	collection := o.Kind == string(proposals.TargetCollection)
	if collection && !s.Owner {
		return "", nil
	}
	held, err := s.Catalog.ManagedOutputItems(ctx, o.ID)
	if err != nil {
		return "", err
	}
	var items []store.ItemDetail
	for _, h := range held[:min(seedFilms, len(held))] {
		d, err := s.Catalog.Item(ctx, s.LibraryID, h.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		} else if err != nil {
			return "", err
		}
		items = append(items, d)
	}
	ids := make([]string, len(items))
	for i, d := range items {
		ids[i] = d.ID
	}
	lines, err := fitLines(s, ids, func(i, alias int) string {
		return candidates.Card(alias, candidateItem(items[i].LibraryItem), s.Tier)
	})
	if err != nil {
		return "", err
	}
	kind := "playlist"
	if collection {
		kind = "collection"
	}
	part := fmt.Sprintf("The user started this chat from their %s %q, which has %s; \"this %s\" means it.", kind, o.Title, s.Kind.Count(len(held)), kind)
	if len(lines) > 0 {
		part += " Some of its " + s.Kind.Many + ":\n" + strings.Join(lines, "\n")
	}
	if collection {
		part += fmt.Sprintf("\nTo add %s to it, call draft_addition with collection %q.", s.Kind.Many, o.Title)
	}
	return part, nil
}
