// Package candidates is the one candidate engine: plain functions over
// catalog data that find groups of items worth proposing, render them as
// compact item cards and fit them to a model's context budget. It never calls
// a model. See docs/specs/agent-context.md, steps 1 and 2.
package candidates

import (
	"cmp"
	"slices"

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

// homeShare is the share of a series that, found in a Plex collection named
// for the same thing, means the series already has its collection.
const homeShare = 0.5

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
}

// Collection is a collection Plex already has. Items are item IDs. The caller
// leaves out collections that are Mithrandir's own managed outputs. A Plex
// collection is never proposed again: it marks its items as already
// organized (see coverage).
type Collection struct {
	ID    string
	Title string
	Items []string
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

// Library is the input to Discover.
type Library struct {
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
func Discover(lib Library) []Group {
	cov := newCoverage(lib)
	all := buckets(lib)
	var series [][]string
	for _, b := range all {
		if b.typ == proposals.TypeSeries {
			series = append(series, b.group().Items)
		}
	}
	var groups []Group
	for _, b := range all {
		g := b.group()
		if b.typ != proposals.TypeSeries && b.typ != proposals.TypeLabel && (cov.sharedWord(g.Items) || twoSeries(g.Items, series)) {
			// A director or studio whose films here share a title word is
			// one franchise, and one whose films are two series is those
			// two again: the series groups or their collections cover it.
			continue
		}
		if !cov.covers(g.Type, g.Items) {
			groups = append(groups, g)
		}
	}
	slices.SortFunc(groups, func(a, b Group) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Key, b.Key))
	})
	return dropOverlaps(groups)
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
	titles      map[string]string // item ID -> title
	collections []namedCollection
	existing    []Existing
}

// namedCollection is a Plex collection with the words that name it: the words of
// its title and the words most of its items' titles share.
type namedCollection struct {
	items []string
	names []string
}

func newCoverage(lib Library) *coverage {
	c := &coverage{titles: make(map[string]string, len(lib.Items)), existing: lib.Existing}
	for _, it := range lib.Items {
		c.titles[it.ID] = it.Title
	}
	for _, col := range lib.Collections {
		c.collections = append(c.collections, namedCollection{items: col.Items, names: append(titleTokens(col.Title), c.sharedWords(col.Items)...)})
	}
	return c
}

// sharedWords are the title words at least 80% of the items share.
func (c *coverage) sharedWords(items []string) []string {
	count := map[string]int{}
	for _, id := range items {
		for _, w := range titleTokens(c.titles[id]) {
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
//   - The group is a series and one Plex collection holds at least 80% of
//     it: the Hobbit films inside a Middle-earth collection. A series has
//     one home.
//   - The group is a series and a Plex collection named for the same thing
//     holds at least half of it: two of three Jurassic World films in
//     "Jurassic Park". The rest are additions to that collection, not a
//     second one.
//
// A director, studio or label group inside a collection is a different way
// to browse and is not covered.
func (c *coverage) covers(typ proposals.Type, items []string) bool {
	var names []string
	if typ == proposals.TypeSeries {
		names = c.sharedWords(items)
	}
	for _, col := range c.collections {
		n := float64(shared(items, col.items))
		switch {
		case n >= overlapShare*float64(max(len(items), len(col.items))):
			return true
		case typ != proposals.TypeSeries:
		case n >= overlapShare*float64(len(items)):
			return true
		case n >= homeShare*float64(len(items)) && slices.ContainsFunc(names, func(w string) bool { return slices.Contains(col.names, w) }):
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
