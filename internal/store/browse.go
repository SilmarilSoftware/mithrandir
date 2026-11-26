package store

import (
	"context"
	"fmt"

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
// in.
type ItemDetail struct {
	LibraryItem
	Collections []string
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

// SearchItems returns a page of a library's live items whose title contains
// query, ignoring ASCII case, ordered by title. An empty query matches all.
// A foreign library has no items.
func (t *Tenant) SearchItems(ctx context.Context, libraryID, query string, offset, limit int) (ItemPage, error) {
	total, err := t.s.q.CountLiveLibraryItems(ctx, db.CountLiveLibraryItemsParams{LibraryID: libraryID, UserID: t.userID, Query: query})
	if err != nil {
		return ItemPage{}, fmt.Errorf("count library items: %w", err)
	}
	rows, err := t.s.q.SearchLiveLibraryItems(ctx, db.SearchLiveLibraryItemsParams{
		LibraryID: libraryID, UserID: t.userID, Query: query, Off: int64(offset), Lim: int64(limit),
	})
	if err != nil {
		return ItemPage{}, fmt.Errorf("search library items: %w", err)
	}
	page := ItemPage{Total: total, Items: make([]LibraryItem, 0, len(rows))}
	for _, r := range rows {
		page.Items = append(page.Items, itemFromRow(r))
	}
	return page, nil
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
	return d, nil
}

// ItemFilter narrows a library's live items. A text filter matches a facet
// value, or for Collection a Plex collection title, exactly, ignoring ASCII
// case. Unset fields (empty or zero) do not filter. Year is one year;
// YearFrom and YearTo bound a range, inclusive.
type ItemFilter struct {
	Actor, Director, Genre, Collection, Label, Studio string
	Year, YearFrom, YearTo                            int
}

// FilterItems returns a page of a library's live items that match every set
// filter, ordered by year, then title, with their facets, and how many
// match in all. A foreign library has no items.
func (t *Tenant) FilterItems(ctx context.Context, libraryID string, f ItemFilter, offset, limit int) (ItemPage, error) {
	ids, err := t.s.q.FilterLiveLibraryItemIDs(ctx, db.FilterLiveLibraryItemIDsParams{
		LibraryID: libraryID, UserID: t.userID, Year: int64(f.Year), YearFrom: int64(f.YearFrom), YearTo: int64(f.YearTo),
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
	it := LibraryItem{ID: r.ID, LibraryID: r.LibraryID, CatalogItem: CatalogItem{
		RatingKey: r.RatingKey, MediaType: r.MediaType, PlexGUID: r.PlexGuid, Title: r.Title, Year: int(r.Year),
		Summary: r.Summary, Thumb: r.Thumb,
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
