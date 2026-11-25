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

// Group size limits. A bucket over MaxItems is split; a part under MinItems
// is dropped.
const (
	MinItems = 2
	MaxItems = 30
)

// overlapShare is the share of the smaller group two groups may have in
// common before the weaker one is dropped, and the share of the same items
// that makes a group match an existing proposal or output.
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
}

// Collection is a collection Plex already has. Items are item IDs. The caller
// leaves out collections that are Mithrandir's own managed outputs.
type Collection struct {
	ID    string
	Title string
	Items []string
}

// Existing is a proposal or managed output that already covers some items.
// A group of the same type with at least 80% of the same items is skipped.
type Existing struct {
	Type  proposals.Type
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
	// "director:ada fixture" or "genre:drama/1980s/1984".
	Key  string
	Type proposals.Type
	// Evidence is one line for the prompt, such as "All 6 share the title
	// root 'Alien'".
	Evidence string
	// Score orders groups: stronger evidence first, then larger groups.
	Score int
	// Items are item IDs in judging order: by billing for actor groups,
	// otherwise by year then title.
	Items []string
}

// Discover finds every candidate group in the library: it builds buckets
// from each source, splits buckets over MaxItems, drops a group that shares
// more than 80% of the smaller one's items with a stronger group, skips
// groups matching an existing proposal or output, and returns the rest
// sorted by score, then key. The same library always gives the same groups.
func Discover(lib Library) []Group {
	var groups []Group
	for _, b := range buckets(lib) {
		groups = append(groups, split(b)...)
	}
	slices.SortFunc(groups, func(a, b Group) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Key, b.Key))
	})
	groups = dropOverlaps(groups)
	return slices.DeleteFunc(groups, func(g Group) bool { return matchesExisting(g, lib.Existing) })
}

// dropOverlaps keeps groups in order, dropping any that shares more than 80%
// of the smaller group's items with a group already kept.
func dropOverlaps(groups []Group) []Group {
	keptBy := map[string][]int{} // item ID -> indexes into kept
	var kept []Group
	for _, g := range groups {
		shared := map[int]int{}
		for _, id := range g.Items {
			for _, k := range keptBy[id] {
				shared[k]++
			}
		}
		overlaps := false
		for k, n := range shared {
			if float64(n) > overlapShare*float64(min(len(g.Items), len(kept[k].Items))) {
				overlaps = true
				break
			}
		}
		if overlaps {
			continue
		}
		for _, id := range g.Items {
			keptBy[id] = append(keptBy[id], len(kept))
		}
		kept = append(kept, g)
	}
	return kept
}

// matchesExisting reports whether an existing proposal or output has the
// group's type and at least 80% of the same items, counted against the
// larger of the two.
func matchesExisting(g Group, existing []Existing) bool {
	in := make(map[string]bool, len(g.Items))
	for _, id := range g.Items {
		in[id] = true
	}
	for _, e := range existing {
		if e.Type != g.Type {
			continue
		}
		n := 0
		for _, id := range e.Items {
			if in[id] {
				n++
			}
		}
		if float64(n) >= overlapShare*float64(max(len(g.Items), len(e.Items))) {
			return true
		}
	}
	return false
}
