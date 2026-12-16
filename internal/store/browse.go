package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// LibrarySummary is a library with the number of its live items.
type LibrarySummary struct {
	Library
	ItemCount int64
}

// ItemPage is one page of a library's live items, and how many match in all.
type ItemPage struct {
	Items []LibraryItem
	Total int64
}

// ItemDetail is one live item with the titles of the Plex collections it is
// in and the proposals it is in that were not rejected.
type ItemDetail struct {
	LibraryItem
	Collections []string
	Proposals   []ItemProposal
}

// ItemProposal is a proposal an item is in.
type ItemProposal struct {
	ID, Title, State string
}

// LibrarySummaries lists the user's libraries that are not gone, by title,
// with their live item counts.
func (t *Tenant) LibrarySummaries(ctx context.Context) ([]LibrarySummary, error) {
	rows, err := t.s.q.ListLibrarySummaries(ctx, t.userID)
	if err != nil {
		return nil, fmt.Errorf("list library summaries: %w", err)
	}
	out := make([]LibrarySummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, LibrarySummary{ItemCount: r.ItemCount, Library: libraryFromRow(db.Library{
			ID: r.ID, UserID: r.UserID, ConnectionID: r.ConnectionID, SectionKey: r.SectionKey, Title: r.Title,
			MediaType: r.MediaType, Enabled: r.Enabled, SyncedAt: r.SyncedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})})
	}
	return out, nil
}

// Library returns one of the user's libraries, or ErrNotFound if it is
// foreign, unknown or gone.
func (t *Tenant) Library(ctx context.Context, id string) (Library, error) {
	row, err := t.s.q.GetLibrary(ctx, db.GetLibraryParams{ID: id, UserID: t.userID})
	if err != nil {
		return Library{}, notFound("library", err)
	}
	return libraryFromRow(row), nil
}

// Collection filters for ItemQuery.
const (
	// InCollection keeps items that are in a Plex collection.
	InCollection = "in"
	// NotInCollection keeps items that are in no Plex collection.
	NotInCollection = "none"
)

// ItemQuery narrows a library's live items for browsing. Unset fields
// (empty or zero) do not filter.
type ItemQuery struct {
	// Text matches titles that contain it, ignoring case, accents and
	// punctuation (searchKey).
	Text string
	// Decade, such as 1920, keeps the items from 1920 to 1929.
	Decade int
	// Genre ignores ASCII case and an optional space on either side of &.
	Genre string
	// Collection is InCollection, NotInCollection or empty.
	Collection string
}

// BrowseItem is a live item with its directors, and whether it is in a
// proposal waiting for review.
type BrowseItem struct {
	LibraryItem
	InProposal bool
}

// BrowsePage is one page of BrowseItems, and how many match in all.
type BrowsePage struct {
	Items []BrowseItem
	Total int64
}

// LibraryFilters are the decades and genres present in a library, to
// browse it by. Genres come the most common first.
type LibraryFilters struct {
	Decades []int
	Genres  []string
}

// Fold the same spaces as the browse queries, leaving Plex's tags intact.
func browseGenre(genre string) string {
	return strings.ReplaceAll(strings.ReplaceAll(genre, " &", "&"), "& ", "&")
}

// BrowseItems returns a page of a library's live items that match q,
// titles that start with q.Text first and then by title, with their
// directors and whether each is in a staged proposal. A foreign library has no items.
//
// The total comes from the library's saved filter counts when q sets at
// most one of decade, genre (without &) and collection and no text, and the library has
// finished a sync; from the page itself when it is the last one; otherwise
// it is counted.
func (t *Tenant) BrowseItems(ctx context.Context, libraryID string, q ItemQuery, offset, limit int) (BrowsePage, error) {
	key := searchKey(q.Text)
	q.Genre = browseGenre(q.Genre)
	total, ok, err := t.savedTotal(ctx, libraryID, q, key)
	if err != nil {
		return BrowsePage{}, err
	}
	var rows []db.LibraryItem
	if key == "" {
		rows, err = t.s.q.ListLiveLibraryItems(ctx, db.ListLiveLibraryItemsParams{
			LibraryID: libraryID, UserID: t.userID, Decade: int64(q.Decade), GenreKey: genreKey(q.Genre), Collection: q.Collection,
			Off: int64(offset), Lim: int64(limit),
		})
	} else {
		var found []db.SearchLiveLibraryItemsRow
		found, err = t.s.q.SearchLiveLibraryItems(ctx, db.SearchLiveLibraryItemsParams{
			LibraryID: libraryID, UserID: t.userID, Query: key, Decade: int64(q.Decade), GenreKey: genreKey(q.Genre), Collection: q.Collection,
			Off: int64(offset), Lim: int64(limit),
		})
		for _, r := range found {
			rows = append(rows, r.LibraryItem)
		}
	}
	if err != nil {
		return BrowsePage{}, fmt.Errorf("search library items: %w", err)
	}
	switch {
	case ok:
	case len(rows) < limit && (len(rows) > 0 || offset == 0):
		// The last page: it says how many match without counting them.
		total = int64(offset + len(rows))
	default:
		total, err = t.s.q.CountLiveLibraryItems(ctx, db.CountLiveLibraryItemsParams{
			LibraryID: libraryID, UserID: t.userID, Query: key, Decade: int64(q.Decade), GenreKey: genreKey(q.Genre), Collection: q.Collection,
		})
		if err != nil {
			return BrowsePage{}, fmt.Errorf("count library items: %w", err)
		}
	}
	page := BrowsePage{Total: total, Items: make([]BrowseItem, 0, len(rows))}
	if len(rows) == 0 {
		return page, nil
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	directors, err := t.s.q.ListItemsFacetValues(ctx, db.ListItemsFacetValuesParams{UserID: t.userID, Kind: facetDirector, Ids: ids})
	if err != nil {
		return BrowsePage{}, fmt.Errorf("list item directors: %w", err)
	}
	byItem := map[string][]string{}
	for _, d := range directors {
		byItem[d.ItemID] = append(byItem[d.ItemID], d.Value)
	}
	staged, err := t.s.q.ListItemsInStagedProposals(ctx, db.ListItemsInStagedProposalsParams{UserID: t.userID, Ids: ids})
	if err != nil {
		return BrowsePage{}, fmt.Errorf("list items in proposals: %w", err)
	}
	for _, r := range rows {
		it := BrowseItem{LibraryItem: itemFromRow(r), InProposal: slices.Contains(staged, r.ID)}
		it.Directors = byItem[r.ID]
		page.Items = append(page.Items, it)
	}
	return page, nil
}

// Kinds of saved filter counts (migration 0048).
const (
	filterAll        = "all"
	filterDecade     = "decade"
	filterGenre      = "genre"
	filterCollection = "collection"
)

// savedTotal returns how many items q matches from the library's saved
// filter counts, when q is one they hold. ok is false when it is not, or
// the library has not finished a sync since it was added.
func (t *Tenant) savedTotal(ctx context.Context, libraryID string, q ItemQuery, key string) (total int64, ok bool, err error) {
	// A film can carry both spellings, so adding their saved counts is unsafe.
	if key != "" || strings.Contains(q.Genre, "&") {
		return 0, false, nil
	}
	kind, value, set := filterAll, "", 0
	if q.Decade != 0 {
		kind, value, set = filterDecade, strconv.Itoa(q.Decade), set+1
	}
	if q.Genre != "" {
		kind, value, set = filterGenre, q.Genre, set+1
	}
	if q.Collection != "" {
		kind, value, set = filterCollection, q.Collection, set+1
	}
	if set > 1 {
		return 0, false, nil
	}
	rows, err := t.s.q.ListLibraryFilters(ctx, db.ListLibraryFiltersParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return 0, false, fmt.Errorf("list library filters: %w", err)
	}
	for _, r := range rows {
		if r.Kind == filterAll {
			ok = true
		}
		if r.Kind == kind && (r.Value == value || kind == filterGenre && strings.EqualFold(r.Value, value)) {
			total += r.Items
		}
	}
	return total, ok, nil
}

// LibraryFilters returns the decades and genres of a library's live items,
// as its last finished sync counted them. A foreign library, or one that
// has not finished a sync, has none.
func (t *Tenant) LibraryFilters(ctx context.Context, libraryID string) (LibraryFilters, error) {
	rows, err := t.s.q.ListLibraryFilters(ctx, db.ListLibraryFiltersParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return LibraryFilters{}, fmt.Errorf("list library filters: %w", err)
	}
	f := LibraryFilters{Decades: []int{}, Genres: []string{}}
	seen := map[string]bool{}
	for _, r := range rows {
		switch r.Kind {
		case filterDecade:
			if d, err := strconv.Atoi(r.Value); err == nil {
				f.Decades = append(f.Decades, d)
			}
		case filterGenre:
			g := browseGenre(r.Value)
			if key := asciiLower(g); !seen[key] {
				seen[key] = true
				f.Genres = append(f.Genres, strings.ReplaceAll(g, "&", " & "))
			}
		}
	}
	slices.Sort(f.Decades)
	return f, nil
}

// RefreshLibraryFilters recounts a library's saved filter counts. It counts
// in a read transaction and then replaces them in a short write, so writers
// do not wait while it counts.
func (t *Tenant) RefreshLibraryFilters(ctx context.Context, libraryID string) error {
	var rows [][]any
	err := t.s.inReadTx(ctx, func(q *db.Queries) error {
		p := db.CountLiveLibraryItemsParams{LibraryID: libraryID, UserID: t.userID}
		all, err := q.CountLiveLibraryItems(ctx, p)
		if err != nil {
			return fmt.Errorf("count library items: %w", err)
		}
		rows = append(rows, []any{filterAll, "", all})
		for _, c := range []string{InCollection, NotInCollection} {
			p.Collection = c
			n, err := q.CountLiveLibraryItems(ctx, p)
			if err != nil {
				return fmt.Errorf("count library items: %w", err)
			}
			rows = append(rows, []any{filterCollection, c, n})
		}
		decades, err := q.CountLibraryDecades(ctx, db.CountLibraryDecadesParams{LibraryID: libraryID, UserID: t.userID})
		if err != nil {
			return fmt.Errorf("count library decades: %w", err)
		}
		for _, d := range decades {
			rows = append(rows, []any{filterDecade, strconv.FormatInt(d.Decade, 10), d.Items})
		}
		genres, err := q.CountLibraryGenres(ctx, db.CountLibraryGenresParams{LibraryID: libraryID, UserID: t.userID})
		if err != nil {
			return fmt.Errorf("count library genres: %w", err)
		}
		for _, g := range genres {
			rows = append(rows, []any{filterGenre, g.Value, g.Items})
		}
		return nil
	})
	if err != nil {
		return err
	}
	enc, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("encode library filters: %w", err)
	}
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if err := q.DeleteLibraryFilters(ctx, db.DeleteLibraryFiltersParams{LibraryID: libraryID, UserID: t.userID}); err != nil {
			return fmt.Errorf("clear library filters: %w", err)
		}
		if err := q.InsertLibraryFilters(ctx, db.InsertLibraryFiltersParams{Rows: string(enc), LibraryID: libraryID, UserID: t.userID}); err != nil {
			return fmt.Errorf("save library filters: %w", err)
		}
		return nil
	})
}

// Item returns one live item of a library with its GUIDs, facets and Plex
// collections, or ErrNotFound.
func (t *Tenant) Item(ctx context.Context, libraryID, id string) (ItemDetail, error) {
	it, err := t.liveItem(ctx, libraryID, id)
	if err != nil {
		return ItemDetail{}, err
	}
	d := ItemDetail{LibraryItem: it}
	if d.GUIDs, err = t.s.q.ListItemGUIDs(ctx, db.ListItemGUIDsParams{ItemID: id, UserID: t.userID}); err != nil {
		return ItemDetail{}, fmt.Errorf("list item guids: %w", err)
	}
	if d.Collections, err = t.s.q.ListItemCollectionTitles(ctx, db.ListItemCollectionTitlesParams{ItemID: id, UserID: t.userID}); err != nil {
		return ItemDetail{}, fmt.Errorf("list item collections: %w", err)
	}
	proposals, err := t.s.q.ListItemProposals(ctx, db.ListItemProposalsParams{ItemID: id, UserID: t.userID})
	if err != nil {
		return ItemDetail{}, fmt.Errorf("list item proposals: %w", err)
	}
	d.Proposals = make([]ItemProposal, 0, len(proposals))
	for _, p := range proposals {
		d.Proposals = append(d.Proposals, ItemProposal{ID: p.ID, Title: p.Title, State: p.State})
	}
	return d, nil
}

// ItemFilter narrows a library's live items. A text filter matches a facet
// value, or for Collection a Plex collection title, exactly, ignoring ASCII
// case. Unset fields (empty or zero) do not filter. Year is one year;
// YearFrom and YearTo bound a range, inclusive.
type ItemFilter struct {
	Actor, Director, Genre, Collection, Label, Studio string
	Year, YearFrom, YearTo                            int
	// MinMinutes and MaxMinutes bound the runtime, rounded to the minute,
	// inclusive. Zero is unset; an item with no runtime matches no set bound.
	MinMinutes, MaxMinutes int
}

// FilterItems returns a page of a library's live items that match every set
// filter, ordered by year, then title, with their facets, and how many
// match in all. A foreign library has no items.
func (t *Tenant) FilterItems(ctx context.Context, libraryID string, f ItemFilter, offset, limit int) (ItemPage, error) {
	ids, err := t.s.q.FilterLiveLibraryItemIDs(ctx, db.FilterLiveLibraryItemIDsParams{
		LibraryID: libraryID, UserID: t.userID, Year: int64(f.Year), YearFrom: int64(f.YearFrom), YearTo: int64(f.YearTo),
		MinMinutes: int64(f.MinMinutes), MaxMinutes: int64(f.MaxMinutes),
		Actor: f.Actor, Director: f.Director, Genre: f.Genre, Studio: f.Studio, Label: f.Label, Collection: f.Collection,
	})
	if err != nil {
		return ItemPage{}, fmt.Errorf("filter library items: %w", err)
	}
	page := ItemPage{Total: int64(len(ids))}
	offset = min(max(0, offset), len(ids))
	ids = ids[offset:min(len(ids), offset+max(0, limit))]
	page.Items = make([]LibraryItem, 0, len(ids))
	for _, id := range ids {
		it, err := t.liveItem(ctx, libraryID, id)
		if err != nil {
			return ItemPage{}, err
		}
		page.Items = append(page.Items, it)
	}
	return page, nil
}

// liveItem returns one live item of a library with its facets, or
// ErrNotFound.
func (t *Tenant) liveItem(ctx context.Context, libraryID, id string) (LibraryItem, error) {
	row, err := t.s.q.GetLiveLibraryItem(ctx, db.GetLiveLibraryItemParams{ID: id, LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return LibraryItem{}, notFound("library item", err)
	}
	it := itemFromRow(row)
	facets, err := t.s.q.ListItemFacets(ctx, db.ListItemFacetsParams{ItemID: id, UserID: t.userID})
	if err != nil {
		return LibraryItem{}, fmt.Errorf("list item facets: %w", err)
	}
	for _, f := range facets {
		it.addFacet(f.Kind, f.Value)
	}
	return it, nil
}

func itemFromRow(r db.LibraryItem) LibraryItem {
	it := LibraryItem{ID: r.ID, LibraryID: r.LibraryID, DetailsID: r.DetailsID.Int64, CatalogItem: CatalogItem{
		RatingKey: r.RatingKey, MediaType: r.MediaType, PlexGUID: r.PlexGuid, Title: r.Title, Year: int(r.Year),
		Summary: r.Summary, Thumb: r.Thumb, Duration: time.Duration(r.DurationMs) * time.Millisecond,
		Seasons: int(r.SeasonCount), Episodes: int(r.EpisodeCount),
	}}
	if r.DeletedAt.Valid {
		it.DeletedAt = fromMillis(r.DeletedAt.Int64)
	}
	return it
}

// PosterSource is where an item's poster comes from: its Plex thumb path,
// empty when Plex has none, and its library's server connection.
type PosterSource struct {
	ItemID, LibraryID, ConnectionID, Thumb string
}

// ItemPosterSource returns a live item's poster source, or ErrNotFound if
// the item is foreign, unknown, deleted or in a gone library.
func (t *Tenant) ItemPosterSource(ctx context.Context, itemID string) (PosterSource, error) {
	row, err := t.s.q.GetItemPosterSource(ctx, db.GetItemPosterSourceParams{ID: itemID, UserID: t.userID})
	if err != nil {
		return PosterSource{}, notFound("item poster", err)
	}
	return PosterSource{ItemID: row.ID, LibraryID: row.LibraryID, ConnectionID: row.ConnectionID, Thumb: row.Thumb}, nil
}

// LiveItems returns the live items of a library among ids, in the order of
// ids. Unknown, deleted and foreign IDs are left out.
func (t *Tenant) LiveItems(ctx context.Context, libraryID string, ids []string) ([]ProposalItem, error) {
	if len(ids) == 0 {
		return []ProposalItem{}, nil
	}
	rows, err := t.s.q.ListLiveItemSummaries(ctx, db.ListLiveItemSummariesParams{LibraryID: libraryID, UserID: t.userID, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("list live items: %w", err)
	}
	byID := make(map[string]ProposalItem, len(rows))
	for _, r := range rows {
		byID[r.ID] = ProposalItem{ID: r.ID, Title: r.Title, Year: int(r.Year)}
	}
	out := make([]ProposalItem, 0, len(rows))
	for _, id := range ids {
		if it, ok := byID[id]; ok {
			out = append(out, it)
			delete(byID, id)
		}
	}
	return out, nil
}
