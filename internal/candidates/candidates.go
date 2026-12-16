// Package candidates is the one candidate engine: plain functions over
// catalog data that find groups of items worth proposing, render them as
// compact item cards and fit them to a model's context budget. It never calls
// a model. See docs/architecture.md, AI.
package candidates

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

// Group size limits. A bucket outside them is not a candidate.
const (
	MinItems = 2
	MaxItems = 30
)

// overlapShare is the share of a group's items that makes it sit inside
// another group, or repeat an existing collection, proposal or output.
const overlapShare = 0.8

// Item is one library item as the engine sees it. Actors are in billing
// order. Studio, Labels and Summary are empty until the catalog syncs them.
type Item struct {
	ID        string
	Title     string
	Year      int
	Genres    []string
	Directors []string
	Actors    []string
	Studio    string
	Labels    []string
	Summary   string
	// Minutes is the runtime, shown after the year when set. Chat sets it;
	// categorization leaves it out.
	Minutes int
	// Seasons is a show's season count, shown after the year when set.
	Seasons int
}

// Collection is a collection Plex already has, including one Mithrandir
// manages. Items are item IDs. A Plex collection is never proposed again: it
// marks its items as already organized (see coverage).
type Collection struct {
	ID    string
	Title string
	Items []string
	// OutputID is the managed output when Mithrandir manages the
	// collection, adopted or made from a proposal. Only then can a series
	// whose home it is grow into it (see Group.Into).
	OutputID string
}

// Existing is a proposal that already covers some items. A group with at
// least 80% of the same items is skipped, whatever its type.
//
// Open means the proposal is still in review, so it can take more items. A
// group of its type that has an item it lacks is then not skipped: judged
// once, its new items join the proposal (see Consolidate).
type Existing struct {
	ID    string
	Type  proposals.Type
	Title string
	Open  bool
	Items []string
}

// Library is the input to Discover. MediaType is the library's, and picks
// the words of the groups' evidence (see media.Of).
type Library struct {
	MediaType   string
	Items       []Item
	Collections []Collection
	Existing    []Existing
}

// Group is one candidate: a set of items, the proposal type the evidence
// suggests, and why the group exists.
type Group struct {
	// Key is stable across runs for the same evidence, such as
	// "director:ada fixture" or "series:harbor watch".
	Key  string
	Type proposals.Type
	// Evidence is one line for the prompt, such as "All 6 share the title
	// root 'alien'".
	Evidence string
	// Score orders groups: stronger evidence first, then larger groups.
	Score int
	// Items are item IDs by year, then title.
	Items []string
	// Into is set on an addition: the managed output of the Plex collection
	// that is the home of a series (see coverage.home). Items are then the
	// films of the series it lacks, Evidence describes the collection, and
	// the question is whether they belong in it. IntoTitle is its title.
	Into      string `json:",omitempty"`
	IntoTitle string `json:",omitempty"`
}

// Discover finds the candidate groups worth judging in the library. It
// builds buckets from each source (series by title, director, studio and
// Plex label), leaves out what the library already has (see coverage) and a
// director or studio that is only one or two series, and drops a group that
// sits inside a stronger one. The rest come back sorted
// by score, then key. The same library always gives the same groups.
//
// The model keeps nearly every group that shares a real trait, so what is
// proposed is decided here: Discover returns few groups on purpose.
//
// A series whose home is a collection Mithrandir manages comes back as an
// addition of the films that collection lacks, if any (see Group.Into).
func Discover(lib Library) []Group {
	cov := newCoverage(lib)
	all := buckets(lib)
	var series [][]string
	for _, b := range all {
		if b.typ == proposals.TypeSeries {
			series = append(series, b.group().Items)
		}
	}
	cov.markFranchises(series)
	var groups, additions []Group
	for _, b := range all {
		g := b.group()
		if b.typ != proposals.TypeSeries && b.typ != proposals.TypeLabel && (cov.sharedWord(g.Items) || twoSeries(g.Items, series)) {
			// A director or studio whose films here share a title word is
			// one franchise, and one whose films are two series is those
			// two again: the series groups or their collections cover it.
			continue
		}
		if b.typ == proposals.TypeSeries {
			if home, ok := cov.home(g.Items); ok {
				if a, ok := cov.addition(g, b.what, home); ok {
					additions = append(additions, a)
				}
				continue
			}
		}
		if !cov.covers(g.Type, g.Items) {
			groups = append(groups, g)
		}
	}
	byScore := func(a, b Group) int { return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Key, b.Key)) }
	slices.SortFunc(groups, byScore)
	groups = append(dropOverlaps(groups), additions...)
	slices.SortStableFunc(groups, byScore)
	return groups
}

// twoSeries reports whether at least 80% of the items are in the two series
// that hold the most of them: a studio whose four films here are two films
// of one series and two of another. A title is in one series at most.
func twoSeries(items []string, series [][]string) bool {
	first, second := 0, 0
	for _, s := range series {
		if n := shared(items, s); n > first {
			first, second = n, first
		} else if n > second {
			second = n
		}
	}
	return float64(first+second) >= overlapShare*float64(len(items))
}

// Unjudged returns the indexes of the groups that still need a verdict, in
// order. judged maps a group's key to the items it had when it was last
// judged. A group needs a verdict when it was never judged, or when it has
// an item that was not in it then: a new film in a series is worth another
// look, a film that left is not.
func Unjudged(groups []Group, judged map[string][]string) []int {
	var out []int
	for i, g := range groups {
		seen, ok := judged[g.Key]
		if !ok || shared(g.Items, seen) < len(g.Items) {
			out = append(out, i)
		}
	}
	return out
}

// dropOverlaps keeps groups in order, dropping one that sits within a group
// already kept. A group is never dropped for containing a stronger, smaller
// one: a director keeps their group when two of their films are also a
// series.
func dropOverlaps(groups []Group) []Group {
	var kept []Group
	for _, g := range groups {
		if !slices.ContainsFunc(kept, func(k Group) bool { return within(g.Items, k.Type, k.Items) }) {
			kept = append(kept, g)
		}
	}
	return kept
}

// within reports whether a group's items sit within a stronger group: at
// least 80% of them are in it, and it is a series or the two nearly match.
func within(items []string, typ proposals.Type, in []string) bool {
	n := float64(shared(items, in))
	return n >= overlapShare*float64(len(items)) && (typ == proposals.TypeSeries || n >= overlapShare*float64(len(in)))
}

// shared counts the items of a that are also in b.
func shared(a, b []string) int {
	n := 0
	for _, id := range a {
		if slices.Contains(b, id) {
			n++
		}
	}
	return n
}

// coverage answers whether the library already has a group: as a Plex
// collection, a proposal or a managed output.
type coverage struct {
	items       map[string]Item
	collections []namedCollection
	existing    []Existing
	kind        media.Kind
}

// namedCollection is a Plex collection with the words that name it: the words of
// its title and the words most of its items' titles share.
type namedCollection struct {
	Collection
	names []string
	// franchise is true when at least 80% of its films are in title series:
	// "Middle Earth" holds two trilogies, "Favourites" a mix.
	franchise bool
}

func newCoverage(lib Library) *coverage {
	c := &coverage{items: make(map[string]Item, len(lib.Items)), existing: lib.Existing, kind: media.Of(lib.MediaType)}
	for _, it := range lib.Items {
		c.items[it.ID] = it
	}
	for _, col := range lib.Collections {
		c.collections = append(c.collections, namedCollection{Collection: col, names: append(titleTokens(col.Title), c.sharedWords(col.Items)...)})
	}
	return c
}

// markFranchises marks the collections whose films are mostly in the
// series.
func (c *coverage) markFranchises(series [][]string) {
	in := map[string]bool{}
	for _, s := range series {
		for _, id := range s {
			in[id] = true
		}
	}
	for i := range c.collections {
		col := &c.collections[i]
		n := 0
		for _, id := range col.Items {
			if in[id] {
				n++
			}
		}
		col.franchise = len(col.Items) > 0 && float64(n) >= overlapShare*float64(len(col.Items))
	}
}

// sharedWords are the title words at least 80% of the items share.
func (c *coverage) sharedWords(items []string) []string {
	count := map[string]int{}
	for _, id := range items {
		for _, w := range titleTokens(c.items[id].Title) {
			count[w]++
		}
	}
	var out []string
	for w, n := range count {
		if float64(n) >= overlapShare*float64(len(items)) {
			out = append(out, w)
		}
	}
	slices.Sort(out)
	return out
}

func (c *coverage) sharedWord(items []string) bool { return len(c.sharedWords(items)) > 0 }

// covers reports whether the library already has a group of the type:
//
//   - A Plex collection, proposal or output has at least 80% of the same
//     items, counted against the larger of the two. A proposal in review of
//     the group's kind does not count while the group has an item it lacks.
//   - The group is a series with a home (see home).
//
// A director, studio or label group inside a collection is a different way
// to browse and is not covered.
func (c *coverage) covers(typ proposals.Type, items []string) bool {
	if _, ok := c.home(items); ok && typ == proposals.TypeSeries {
		return true
	}
	for _, col := range c.collections {
		if float64(shared(items, col.Items)) >= overlapShare*float64(max(len(items), len(col.Items))) {
			return true
		}
	}
	for _, e := range c.existing {
		n := shared(items, e.Items)
		if e.Open && sameKind(e.Type, typ) && n < len(items) {
			continue
		}
		if float64(n) >= overlapShare*float64(max(len(items), len(e.Items))) {
			return true
		}
	}
	return false
}

// home returns the Plex collection a series already lives in, judged by
// its films. A series has one home, the collection that holds the most of
// its films, when that collection holds:
//
//   - at least 80% of them: the Hobbit films inside a Middle-earth
//     collection;
//   - more than half of them, and is itself mostly franchise films: three
//     of four Lord of the Rings films in "Middle Earth", next to the
//     Hobbit;
//   - at least half of them, and is named for the same thing: two of three
//     Jurassic World films in "Jurassic Park".
//
// A series two thirds inside "Favourites" has no home: it is still worth a
// collection of its own.
func (c *coverage) home(items []string) (Collection, bool) {
	var names []string
	best, most := -1, 0
	for i, col := range c.collections {
		n := shared(items, col.Items)
		if n <= most {
			continue
		}
		half := 2 * n
		if names == nil {
			names = c.sharedWords(items)
		}
		switch {
		case float64(n) >= overlapShare*float64(len(items)),
			half > len(items) && col.franchise,
			half >= len(items) && slices.ContainsFunc(names, func(w string) bool { return slices.Contains(col.names, w) }):
			best, most = i, n
		}
	}
	if best < 0 {
		return Collection{}, false
	}
	return c.collections[best].Collection, true
}

// sampleFilms is how many of a collection's films describe it to the model.
const sampleFilms = 5

// addition turns a series whose home is the collection into the question
// whether the films it lacks belong in it. It returns false when the
// collection has them all, or Mithrandir does not manage it: then the
// series is covered. what completes "the movies that ..." (or shows).
func (c *coverage) addition(g Group, what string, home Collection) (Group, bool) {
	var missing, in []string
	for _, id := range g.Items {
		if slices.Contains(home.Items, id) {
			in = append(in, id)
		} else {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 || home.OutputID == "" {
		return Group{}, false
	}
	// The series' own films first: they are what the others are measured
	// against.
	var sample []string
	for _, id := range slices.Concat(in, home.Items) {
		if line := TitleLine(c.items[id].Title, c.items[id].Year, 0); !slices.Contains(sample, line) && len(sample) < sampleFilms {
			sample = append(sample, line)
		}
	}
	rest := fmt.Sprintf("the other %d are listed below", len(missing))
	if len(missing) == 1 {
		rest = "the other one is listed below"
	}
	return Group{
		Key: "into:" + home.OutputID + ":" + g.Key, Type: g.Type, Score: g.Score, Items: missing,
		Into: home.OutputID, IntoTitle: home.Title,
		Evidence: fmt.Sprintf("The collection '%s' has %d %s, among them %s. It holds %d of the %d %s that %s; %s",
			home.Title, len(home.Items), c.kind.Many, strings.Join(sample, "; "), len(in), len(g.Items), c.kind.Many, what, rest),
	}, true
}

// open returns the proposal in review that a kept result belongs to, if
// any: one of its kind that is named for the same thing, or that shares at
// least 80% of either's items. The first in the library's order wins.
func (c *coverage) open(typ proposals.Type, title string, items []string) (Existing, bool) {
	name := nameKey(title)
	for _, e := range c.existing {
		if !e.Open || !sameKind(e.Type, typ) || len(e.Items) == 0 {
			continue
		}
		n := float64(shared(items, e.Items))
		if (name != "" && name == nameKey(e.Title)) || n >= overlapShare*float64(min(len(items), len(e.Items))) {
			return e, true
		}
	}
	return Existing{}, false
}
