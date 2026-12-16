package chat

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Page sizes of filter_library.
const (
	defaultFilterLimit = 20
	maxFilterLimit     = 50
)

// maxInspect is the most items one inspect_items call takes.
const maxInspect = 20

// Detail caps of an inspect_items card.
const (
	inspectActors       = 10
	inspectSummaryWords = 100
)

// LibraryTools are the tools that read the conversation's library.
func LibraryTools() []Tool {
	return []Tool{SearchLibrary(), SimilarItems(), FilterLibrary(), InspectItems(), SuggestCandidates()}
}

// FilterInput is the input of filter_library. Every field is optional; the
// filters that are set must all match.
type FilterInput struct {
	Actor      string `json:"actor,omitempty" jsonschema_description:"An actor's name, exactly as on the item"`
	Director   string `json:"director,omitempty" jsonschema_description:"A director's name, exactly as on the item"`
	Genre      string `json:"genre,omitempty"`
	Collection string `json:"collection,omitempty" jsonschema_description:"The title of a collection the items are in"`
	Label      string `json:"label,omitempty" jsonschema_description:"A Plex label"`
	Studio     string `json:"studio,omitempty"`
	Year       int    `json:"year,omitempty" jsonschema_description:"One release year"`
	YearFrom   int    `json:"yearFrom,omitempty" jsonschema_description:"The earliest release year, inclusive"`
	YearTo     int    `json:"yearTo,omitempty" jsonschema_description:"The latest release year, inclusive"`
	MinMinutes int    `json:"minMinutes,omitempty" jsonschema_description:"The shortest runtime in minutes, inclusive"`
	MaxMinutes int    `json:"maxMinutes,omitempty" jsonschema_description:"The longest runtime in minutes, inclusive, such as 90 for items under 90 minutes"`
	Offset     int    `json:"offset,omitempty" jsonschema_description:"Items to skip: the nextOffset of an earlier result"`
	Limit      int    `json:"limit,omitempty" jsonschema_description:"Most items to return, up to 50 (default 20)"`
}

// FilterResult is the output of filter_library. Cards is one item card per
// line, alias first. NextOffset is set when more items match than are shown.
// Note says why a runtime filter may have matched nothing.
type FilterResult struct {
	Total      int64  `json:"total"`
	Cards      string `json:"cards"`
	NextOffset int    `json:"nextOffset,omitempty"`
	Note       string `json:"note,omitempty"`
}

// noRuntimeNote is filter_library's note when a runtime filter matched
// nothing: items whose runtime is unknown never match one.
const noRuntimeNote = "Items with no known runtime never match minMinutes or maxMinutes. A library synced before runtimes were kept has none until its next sync."

// FilterLibrary lists the library's items that match metadata filters.
func FilterLibrary() Tool {
	return Define("filter_library",
		"List items of the library by actor, director, genre, collection, label, studio, year or year range, and runtime in minutes. "+
			"Returns item cards, one per line, starting with the item's alias, with the year and runtime after the title. Page with offset.",
		filterLibrary)
}

func filterLibrary(ctx context.Context, s *Session, in FilterInput) (any, error) {
	f := store.ItemFilter{
		Actor: strings.TrimSpace(in.Actor), Director: strings.TrimSpace(in.Director), Genre: strings.TrimSpace(in.Genre),
		Collection: strings.TrimSpace(in.Collection), Label: strings.TrimSpace(in.Label), Studio: strings.TrimSpace(in.Studio),
		Year: in.Year, YearFrom: in.YearFrom, YearTo: in.YearTo, MinMinutes: in.MinMinutes, MaxMinutes: in.MaxMinutes,
	}
	switch {
	case in.Year < 0 || in.YearFrom < 0 || in.YearTo < 0:
		return nil, errors.New("years cannot be negative")
	case in.YearFrom > 0 && in.YearTo > 0 && in.YearFrom > in.YearTo:
		return nil, fmt.Errorf("yearFrom %d is after yearTo %d", in.YearFrom, in.YearTo)
	case in.MinMinutes < 0 || in.MaxMinutes < 0:
		return nil, errors.New("minutes cannot be negative")
	case in.MinMinutes > 0 && in.MaxMinutes > 0 && in.MinMinutes > in.MaxMinutes:
		return nil, fmt.Errorf("minMinutes %d is over maxMinutes %d", in.MinMinutes, in.MaxMinutes)
	case in.Offset < 0 || in.Limit < 0:
		return nil, errors.New("offset and limit cannot be negative")
	}
	limit := in.Limit
	if limit == 0 {
		limit = defaultFilterLimit
	}
	limit = min(limit, maxFilterLimit)
	page, err := s.Catalog.FilterItems(ctx, s.LibraryID, f, in.Offset, limit)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(page.Items))
	for i, it := range page.Items {
		ids[i] = it.ID
	}
	lines, err := fitLines(s, ids, func(i, alias int) string {
		return candidates.Card(alias, candidateItem(page.Items[i]), s.Tier)
	})
	if err != nil {
		return nil, err
	}
	out := FilterResult{Total: page.Total, Cards: strings.Join(lines, "\n")}
	if next := in.Offset + len(lines); int64(next) < page.Total {
		out.NextOffset = next
	}
	if page.Total == 0 && (in.MinMinutes > 0 || in.MaxMinutes > 0) {
		out.Note = noRuntimeNote
	}
	return out, nil
}

// InspectInput is the input of inspect_items.
type InspectInput struct {
	Items []int `json:"items" jsonschema_description:"Aliases of items from earlier results, up to 20"`
}

// InspectResult is the output of inspect_items: one detailed card per line,
// alias first. Omitted are the aliases left out to stay within the budget.
type InspectResult struct {
	Cards   string `json:"cards"`
	Omitted []int  `json:"omitted,omitempty"`
}

// InspectItems returns the exact facts of items the model already knows.
func InspectItems() Tool {
	return Define("inspect_items",
		"Get the exact facts of items by alias: runtime, genres, directors, cast, studio, labels, collections and summary.",
		inspectItems)
}

func inspectItems(ctx context.Context, s *Session, in InspectInput) (any, error) {
	if len(in.Items) == 0 {
		return nil, errors.New("give at least one item alias")
	}
	if len(in.Items) > maxInspect {
		return nil, fmt.Errorf("give at most %d item aliases, not %d", maxInspect, len(in.Items))
	}
	seen := map[int]bool{}
	var aliases []int
	var ids []string
	var items []store.ItemDetail
	for _, alias := range in.Items {
		if seen[alias] {
			continue
		}
		seen[alias] = true
		id, ok := s.Aliases.ID(alias)
		if !ok {
			return nil, fmt.Errorf("no item has the alias %d", alias)
		}
		d, err := s.Catalog.Item(ctx, s.LibraryID, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("item %d is not in this library", alias)
		}
		if err != nil {
			return nil, err
		}
		aliases = append(aliases, alias)
		ids = append(ids, id)
		items = append(items, d)
	}
	lines, err := fitLines(s, ids, func(i, alias int) string { return detailCard(alias, items[i]) })
	if err != nil {
		return nil, err
	}
	return InspectResult{Cards: strings.Join(lines, "\n"), Omitted: aliases[len(lines):]}, nil
}

// fitLines renders the cards of the items with the given IDs, in order,
// until the next card would go over the session's item budget. Each card
// shown gets its item's alias; a card cut for budget hands out none, so the
// model never meets a gap in the numbers. It fails only when not even the
// first card fits.
func fitLines(s *Session, ids []string, render func(i, alias int) string) ([]string, error) {
	lines := make([]string, 0, len(ids))
	total := 0
	for i, id := range ids {
		fits := s.Aliases.AliasIf(id, func(alias int) bool {
			line := render(i, alias)
			cost := candidates.EstimateTokens(line + "\n")
			if total+cost > s.ItemTokens {
				return false
			}
			lines = append(lines, line)
			total += cost
			return true
		})
		if !fits {
			break
		}
	}
	if len(lines) == 0 && len(ids) > 0 {
		return nil, errors.New("the item budget is too small for one item card")
	}
	return lines, nil
}

func candidateItem(it store.LibraryItem) candidates.Item {
	return candidates.Item{
		ID: it.ID, Title: it.Title, Year: it.Year, Genres: it.Genres, Directors: it.Directors,
		Actors: it.Cast, Studio: it.Studio, Labels: it.Labels, Summary: it.Summary, Minutes: minutes(it.Duration), Seasons: it.Seasons,
	}
}

// minutes is a runtime rounded to the minute, as filter_library compares it.
func minutes(d time.Duration) int { return int((d + 30*time.Second) / time.Minute) }

// detailCard renders every fact of an item as a line, with its alias first:
//
//	3 | Alien (1979, 117 min) | genres: Sci-Fi, Horror | directors: Ridley Scott | cast: ... | studio: ... | summary: ...
//
// A show's runtime is an episode's, and its seasons and episodes follow
// its title. Empty fields are left out; cast and summary are cut to a
// length.
func detailCard(alias int, d store.ItemDetail) string {
	f := []string{strconv.Itoa(alias), candidates.TitleLine(d.Title, d.Year, minutes(d.Duration))}
	if d.Seasons > 0 {
		f = append(f, fmt.Sprintf("seasons: %d, episodes: %d", d.Seasons, d.Episodes))
	}
	add := func(name string, values []string) {
		if len(values) > 0 {
			f = append(f, name+": "+strings.Join(values, ", "))
		}
	}
	add("genres", d.Genres)
	add("directors", d.Directors)
	add("cast", d.Cast[:min(inspectActors, len(d.Cast))])
	if d.Studio != "" {
		add("studio", []string{d.Studio})
	}
	add("labels", d.Labels)
	add("collections", d.Collections)
	if w := strings.Fields(d.Summary); len(w) > 0 {
		sum := strings.Join(w[:min(inspectSummaryWords, len(w))], " ")
		if len(w) > inspectSummaryWords {
			sum += "..."
		}
		f = append(f, "summary: "+sum)
	}
	return strings.Join(f, " | ")
}
