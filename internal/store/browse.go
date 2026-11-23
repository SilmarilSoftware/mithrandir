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

// LibrarySummaries lists the user's libraries by title with their live item
// counts.
func (t *Tenant) LibrarySummaries(ctx context.Context) ([]LibrarySummary, error) {
	rows, err := t.s.q.ListLibrarySummaries(ctx, t.userID)
	if err != nil {
		return nil, fmt.Errorf("list library summaries: %w", err)
	}
	out := make([]LibrarySummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, LibrarySummary{ItemCount: r.ItemCount, Library: libraryFromRow(db.Library{
			ID: r.ID, UserID: r.UserID, ConnectionID: r.ConnectionID, SectionKey: r.SectionKey, Title: r.Title,
			MediaType: r.MediaType, SyncedAt: r.SyncedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})})
	}
	return out, nil
}

// Library returns one of the user's libraries, or ErrNotFound.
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
	row, err := t.s.q.GetLiveLibraryItem(ctx, db.GetLiveLibraryItemParams{ID: id, LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return ItemDetail{}, notFound("library item", err)
	}
	d := ItemDetail{LibraryItem: itemFromRow(row)}
	facets, err := t.s.q.ListItemFacets(ctx, db.ListItemFacetsParams{ItemID: id, UserID: t.userID})
	if err != nil {
		return ItemDetail{}, fmt.Errorf("list item facets: %w", err)
	}
	for _, f := range facets {
		switch f.Kind {
		case "director":
			d.Directors = append(d.Directors, f.Value)
		case "genre":
			d.Genres = append(d.Genres, f.Value)
		case "actor":
			d.Cast = append(d.Cast, f.Value)
		}
	}
	if d.GUIDs, err = t.s.q.ListItemGUIDs(ctx, db.ListItemGUIDsParams{ItemID: id, UserID: t.userID}); err != nil {
		return ItemDetail{}, fmt.Errorf("list item guids: %w", err)
	}
	if d.Collections, err = t.s.q.ListItemCollectionTitles(ctx, db.ListItemCollectionTitlesParams{ItemID: id, UserID: t.userID}); err != nil {
		return ItemDetail{}, fmt.Errorf("list item collections: %w", err)
	}
	return d, nil
}

func itemFromRow(r db.LibraryItem) LibraryItem {
	it := LibraryItem{ID: r.ID, LibraryID: r.LibraryID, CatalogItem: CatalogItem{
		RatingKey: r.RatingKey, MediaType: r.MediaType, PlexGUID: r.PlexGuid, Title: r.Title, Year: int(r.Year),
	}}
	if r.DeletedAt.Valid {
		it.DeletedAt = fromMillis(r.DeletedAt.Int64)
	}
	return it
}
