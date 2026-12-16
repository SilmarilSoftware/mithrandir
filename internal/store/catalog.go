package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// Library is one library section of a connected server, as this user sees it.
// SyncedAt is zero until a sync of it has finished. Gone libraries, whose
// section a later sync no longer saw, are left out of library lookups.
// Enabled is whether Mithrandir organises it: sync, indexing and
// auto-categorize skip a library that is not.
type Library struct {
	ID, ConnectionID, SectionKey, Title, MediaType string
	Enabled                                        bool
	SyncedAt, CreatedAt, UpdatedAt                 time.Time
	// SyncStartedAt is when the sync that finished at SyncedAt started.
	// What it read from Plex is at least that recent, and may be no more
	// recent. LibrarySummaries leaves it zero.
	SyncStartedAt time.Time
}

// CatalogItem is an item as a sync reads it from Plex.
type CatalogItem struct {
	RatingKey, MediaType, PlexGUID, Title string
	Year                                  int
	// Studio and Summary are empty when Plex has none.
	Studio, Summary string
	// GUIDs are external IDs such as "imdb://tt0013442".
	GUIDs, Directors, Genres, Cast []string
	// Labels are the item's Plex labels.
	Labels []string
	// Thumb is the item's Plex poster path, such as
	// /library/metadata/100/thumb/1700000000, or empty.
	Thumb string
	// Duration is the item's runtime, or zero when Plex has none.
	Duration time.Duration
	// Seasons and Episodes count a show's seasons and episodes; both are
	// zero for a film. They are left out of the hashes' encoding when zero,
	// so adding them changed no film's hash.
	Seasons  int `json:",omitempty"`
	Episodes int `json:",omitempty"`
}

// Facet kinds stored in item_facets.
const (
	facetDirector = "director"
	facetGenre    = "genre"
	facetActor    = "actor"
	facetStudio   = "studio"
	facetLabel    = "label"
)

// facets returns the item's facet values by kind. The studio is a facet
// with at most one value.
func (it CatalogItem) facets() map[string][]string {
	return map[string][]string{
		facetDirector: it.Directors, facetGenre: it.Genres, facetActor: it.Cast,
		facetStudio: {it.Studio}, facetLabel: it.Labels,
	}
}

// detailsHashVersion starts every details hash. Change it when what an
// item stores from its details changes, so every item is written again.
// v2: items link to a shared details row.
const detailsHashVersion = "item-details-v2\n"

// sharedHashVersion starts every shared hash. Change it when what the rows
// under a shared details row hold changes, so every item links to a new one.
const sharedHashVersion = "shared-details-v1\n"

// detailsHash identifies everything a sync stores for the item: every field
// of CatalogItem, so a field added later is covered too. An item whose
// stored hash matches is left as it is.
func (it CatalogItem) detailsHash() string { return hex.EncodeToString(it.hash(detailsHashVersion)) }

// sharedHash identifies the details users share: every field of
// the item but its rating key, poster path, runtime and a show's counts,
// which belong to one server or change with each episode and stay on the
// user's own item row. Items with the same hash link to the same details
// row, so a new poster or episode in Plex moves nothing shared.
func (it CatalogItem) sharedHash() []byte {
	it.RatingKey, it.Thumb, it.Duration, it.Seasons, it.Episodes = "", "", 0, 0, 0
	return it.hash(sharedHashVersion)
}

// hash returns the SHA-256 of version and the item, or nil if the item
// cannot be encoded.
func (it CatalogItem) hash(version string) []byte {
	b, err := json.Marshal(it)
	if err != nil {
		return nil // Matches no stored hash; a sync fails on it.
	}
	sum := sha256.Sum256(append([]byte(version), b...))
	return sum[:]
}

// addFacet appends one stored facet value to the item.
func (it *CatalogItem) addFacet(kind, value string) {
	switch kind {
	case facetDirector:
		it.Directors = append(it.Directors, value)
	case facetGenre:
		it.Genres = append(it.Genres, value)
	case facetActor:
		it.Cast = append(it.Cast, value)
	case facetStudio:
		it.Studio = value
	case facetLabel:
		it.Labels = append(it.Labels, value)
	}
}

// LibraryItem is a stored item. DeletedAt is set once a finished sync no
// longer saw it.
type LibraryItem struct {
	ID, LibraryID string
	CatalogItem
	DeletedAt time.Time
	// DetailsID names the shared details row the item linked to when it was
	// read. It means something only next to this item: saving
	// an embedding passes it back, so a vector made from these details is
	// not saved to others a sync gave the item meanwhile.
	DetailsID int64
}

// CatalogCollection is an existing Plex collection as a sync reads it.
type CatalogCollection struct {
	RatingKey, Title, Subtype string
	// Smart marks a smart collection, whose films come from rules. It stays
	// in the mirror but is never adoptable.
	Smart          bool
	ItemRatingKeys []string
}

// PlexCollection is a stored Plex collection. Its ItemRatingKeys hold only
// members that are live items in the catalog.
type PlexCollection struct {
	ID, LibraryID string
	CatalogCollection
}

// SaveLibrary records one section of the user's connection, enabled or not
// as enabledIfNew says, or updates the title and media type of a library it
// already recorded, which keeps its enabled flag.
func (t *Tenant) SaveLibrary(ctx context.Context, connectionID, sectionKey, title, mediaType string, enabledIfNew bool) (Library, error) {
	n, err := t.s.q.UpsertLibrary(ctx, db.UpsertLibraryParams{
		ID: t.s.newID(), SectionKey: sectionKey, Title: title, MediaType: mediaType, Enabled: boolInt(enabledIfNew),
		Now: t.s.nowMillis(), ConnectionID: connectionID, UserID: t.userID,
	})
	if err := rowsOrNotFound("save library", n, err); err != nil {
		return Library{}, err
	}
	row, err := t.s.q.GetLibraryBySection(ctx, db.GetLibraryBySectionParams{
		ConnectionID: connectionID, SectionKey: sectionKey, UserID: t.userID,
	})
	if err != nil {
		return Library{}, notFound("library", err)
	}
	return libraryFromRow(row), nil
}

// TurnOnMemberLibraries turns on every library a member's connection has
// recorded. A member cannot turn libraries on, so an off one would never be
// read. It does nothing for an admin, whose libraries are their own choice.
func (t *Tenant) TurnOnMemberLibraries(ctx context.Context, connectionID string) error {
	err := t.s.q.TurnOnMemberLibraries(ctx, db.TurnOnMemberLibrariesParams{Now: t.s.nowMillis(), ConnectionID: connectionID, UserID: t.userID})
	if err != nil {
		return fmt.Errorf("turn on member libraries: %w", err)
	}
	return nil
}

// SetLibraryEnabled turns one of the admin's own libraries on or off. A
// foreign, unknown or gone library is ErrNotFound.
func (a *Admin) SetLibraryEnabled(ctx context.Context, libraryID string, enabled bool) error {
	n, err := a.t.s.q.AdminSetLibraryEnabled(ctx, db.AdminSetLibraryEnabledParams{
		Enabled: boolInt(enabled), Now: a.t.s.nowMillis(), ID: libraryID, AdminID: a.t.userID,
	})
	return rowsOrNotFound("set library enabled", n, err)
}

// KeepLibrary clears the gone mark of one of the user's libraries, for a
// finished sync that saw its section but did not read it because it is off.
func (t *Tenant) KeepLibrary(ctx context.Context, libraryID string) error {
	_, err := t.s.q.ClearLibraryGone(ctx, db.ClearLibraryGoneParams{Now: t.s.nowMillis(), LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return fmt.Errorf("keep library: %w", err)
	}
	return nil
}

// Libraries lists the user's libraries that are not gone, by title.
func (t *Tenant) Libraries(ctx context.Context) ([]Library, error) {
	rows, err := t.s.q.ListLibraries(ctx, t.userID)
	if err != nil {
		return nil, fmt.Errorf("list libraries: %w", err)
	}
	out := make([]Library, 0, len(rows))
	for _, r := range rows {
		out = append(out, libraryFromRow(r))
	}
	return out, nil
}

// MarkGoneLibraries marks gone each library of the user's connection whose
// section a finished sync of the connection no longer saw, and returns how
// many it newly marked. A gone library keeps its items and proposals, but
// Library, Libraries and LibrarySummaries leave it out until a later sync
// finishes it again. Another user's connection has nothing to mark.
func (t *Tenant) MarkGoneLibraries(ctx context.Context, connectionID string, seenSectionKeys []string) (int64, error) {
	var marked int64
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		keys, err := q.ListConnectionSectionKeys(ctx, db.ListConnectionSectionKeysParams{ConnectionID: connectionID, UserID: t.userID})
		if err != nil {
			return fmt.Errorf("list connection libraries: %w", err)
		}
		now := sql.NullInt64{Int64: t.s.nowMillis(), Valid: true}
		for _, k := range keys {
			if slices.Contains(seenSectionKeys, k) {
				continue
			}
			n, err := q.MarkLibraryGone(ctx, db.MarkLibraryGoneParams{Now: now, ConnectionID: connectionID, SectionKey: k, UserID: t.userID})
			if err != nil {
				return fmt.Errorf("mark library gone: %w", err)
			}
			marked += n
		}
		return nil
	})
	return marked, err
}

// SaveLibraryItems is SyncLibraryItems for callers that only want the IDs
// of the items it added.
func (t *Tenant) SaveLibraryItems(ctx context.Context, libraryID, syncID string, items []CatalogItem) (added []string, err error) {
	saved, err := t.SyncLibraryItems(ctx, libraryID, syncID, items)
	return saved.Added, err
}

// SavedItems is what SyncLibraryItems did with a page of items.
type SavedItems struct {
	// Added are the IDs of the items it saved for the first time.
	Added []string
	// Changed counts the stored items it rewrote: those whose details
	// changed, and those that come back after a sync marked them deleted.
	Changed int
}

// SyncLibraryItems saves one page of a sync of a library in one
// transaction and marks its items seen by syncID. An item already stored
// with the same details (detailsHash) and not deleted is only marked seen;
// its row is left as it is. Every other item is written in full and linked
// to the shared details row of its sharedHash. If no user's sync has read
// the same details before, that row is added, with its facets and GUIDs
// written together for the page; if one has, nothing shared is written.
func (t *Tenant) SyncLibraryItems(ctx context.Context, libraryID, syncID string, items []CatalogItem) (saved SavedItems, err error) {
	hashes := make([]string, len(items))
	keys := make([]string, len(items))
	for i, it := range items {
		hashes[i], keys[i] = it.detailsHash(), it.RatingKey
	}
	err = t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		saved = SavedItems{}
		stored, err := q.ListItemSyncStates(ctx, db.ListItemSyncStatesParams{LibraryID: libraryID, UserID: t.userID, RatingKeys: keys})
		if err != nil {
			return fmt.Errorf("read stored items: %w", err)
		}
		byKey := make(map[string]db.ListItemSyncStatesRow, len(stored))
		for _, r := range stored {
			byKey[r.RatingKey] = r
		}
		var seen, rewrite []string
		var write []int // indexes into items of the items to write
		for i, it := range items {
			r, ok := byKey[it.RatingKey]
			switch {
			case ok && r.DetailsHash == hashes[i] && r.Deleted == 0:
				seen = append(seen, r.ID)
			case ok:
				rewrite = append(rewrite, r.ID)
				write = append(write, i)
			default:
				write = append(write, i)
			}
		}
		if len(seen) > 0 {
			if err := q.MarkItemsSeen(ctx, db.MarkItemsSeenParams{SyncID: syncID, UserID: t.userID, Ids: seen}); err != nil {
				return fmt.Errorf("mark items seen: %w", err)
			}
		}
		shared := make([]string, len(write))
		for n, i := range write {
			shared[n] = string(items[i].sharedHash())
		}
		details, added, err := t.s.itemDetails(ctx, q, shared)
		if err != nil {
			return err
		}
		var facets, guids [][]any
		for n, i := range write {
			it := items[i]
			newID := t.s.newID()
			id, err := q.UpsertLibraryItem(ctx, db.UpsertLibraryItemParams{
				ID: newID, RatingKey: it.RatingKey, MediaType: it.MediaType, PlexGuid: it.PlexGUID,
				Title: it.Title, SearchTitle: searchKey(it.Title), Year: int64(it.Year), Summary: it.Summary, Thumb: it.Thumb,
				DurationMs: it.Duration.Milliseconds(), SeasonCount: int64(it.Seasons), EpisodeCount: int64(it.Episodes), DetailsHash: hashes[i], DetailsID: details[shared[n]], GenreKeys: genreKeys(it.Genres), SyncID: syncID, Now: t.s.nowMillis(),
				LibraryID: libraryID, UserID: t.userID,
			})
			if err != nil {
				return notFound("save library item", err)
			}
			if id == newID {
				saved.Added = append(saved.Added, id)
			}
			detailsID := details[shared[n]]
			if !added[detailsID] {
				continue // the facets and GUIDs of these details are stored
			}
			delete(added, detailsID)
			for kind, values := range it.facets() {
				for pos, v := range values {
					if v != "" {
						facets = append(facets, []any{detailsID, kind, v, pos})
					}
				}
			}
			for _, g := range it.GUIDs {
				if g != "" {
					guids = append(guids, []any{detailsID, g})
				}
			}
		}
		saved.Changed = len(rewrite)
		return insertSharedDetails(ctx, q, facets, guids)
	})
	return saved, err
}

// insertSharedDetails writes the facet rows ([details_id, kind, value,
// position]) and GUID rows ([details_id, guid]) of shared details rows the
// caller's sync has just added, in one statement each.
func insertSharedDetails(ctx context.Context, q *db.Queries, facets, guids [][]any) error {
	if len(facets) > 0 {
		rows, err := json.Marshal(facets)
		if err != nil {
			return fmt.Errorf("encode item facets: %w", err)
		}
		if err := q.InsertItemFacets(ctx, string(rows)); err != nil {
			return fmt.Errorf("save item facets: %w", err)
		}
	}
	if len(guids) > 0 {
		rows, err := json.Marshal(guids)
		if err != nil {
			return fmt.Errorf("encode item guids: %w", err)
		}
		if err := q.InsertItemGUIDs(ctx, string(rows)); err != nil {
			return fmt.Errorf("save item guids: %w", err)
		}
	}
	return nil
}

// itemDetails returns the ID of the shared details row of each hash (the
// bytes of an item's sharedHash), adding a row for a hash that has none,
// and which of those rows it added: the caller writes what hangs under
// them. It is the one place a shared row is found by its hash instead of
// through an item: the hashes are of details the caller's sync has just
// read from Plex.
func (s *Store) itemDetails(ctx context.Context, q *db.Queries, hashes []string) (ids map[string]int64, added map[int64]bool, err error) {
	ids, added = make(map[string]int64, len(hashes)), map[int64]bool{}
	if len(hashes) == 0 {
		return ids, added, nil
	}
	hexes := make([]string, len(hashes))
	for i, h := range hashes {
		if h == "" {
			return nil, nil, errors.New("hash item details: an item has no hash")
		}
		hexes[i] = hex.EncodeToString([]byte(h))
	}
	arg, err := json.Marshal(hexes)
	if err != nil {
		return nil, nil, fmt.Errorf("encode item details: %w", err)
	}
	rows, err := q.InsertItemDetails(ctx, db.InsertItemDetailsParams{Now: s.nowMillis(), Hashes: string(arg)})
	if err != nil {
		return nil, nil, fmt.Errorf("add item details: %w", err)
	}
	for _, r := range rows {
		ids[string(r.Hash)] = r.ID
		added[r.ID] = true
	}
	var stored [][]byte
	for _, h := range hashes {
		if _, ok := ids[h]; !ok {
			stored = append(stored, []byte(h))
		}
	}
	if len(stored) == 0 {
		return ids, added, nil
	}
	found, err := q.ListItemDetailsByHash(ctx, stored)
	if err != nil {
		return nil, nil, fmt.Errorf("find item details: %w", err)
	}
	for _, r := range found {
		ids[string(r.Hash)] = r.ID
	}
	return ids, added, nil
}

// unlinkedDetailsBatch is how many shared details rows one transaction of
// the clean-up deletes. After an upgrade or a change to every film the
// clean-up has a whole library's rows to delete, each with a vector: in one
// transaction that would hold up every other write for many seconds.
// Store.unlinkedBatch holds it, so tests can shrink it.
const unlinkedDetailsBatch = 2000

// dropUnlinkedItemDetails deletes the shared details rows no item of any
// user links to or is searched by, with everything under them, a batch per
// transaction, walking the rows once.
func (s *Store) dropUnlinkedItemDetails(ctx context.Context) error {
	after := int64(0)
	for {
		var deleted []int64
		err := s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) (err error) {
			deleted, err = q.DeleteUnlinkedItemDetails(ctx, db.DeleteUnlinkedItemDetailsParams{AfterID: after, Lim: int64(s.unlinkedBatch)})
			return err
		})
		if err != nil {
			return fmt.Errorf("delete unlinked item details: %w", err)
		}
		if len(deleted) < s.unlinkedBatch {
			return nil
		}
		after = slices.Max(deleted)
	}
}

// FirstSyncedItemIDs returns the IDs of the library's live items that the
// sync syncID saved first, by title. Unlike SaveLibraryItems' added items,
// they include those an earlier failed attempt of the same sync saved.
func (t *Tenant) FirstSyncedItemIDs(ctx context.Context, libraryID, syncID string) ([]string, error) {
	if syncID == "" {
		return nil, nil // Items saved before syncs were recorded have none.
	}
	ids, err := t.s.q.ListItemIDsFirstSynced(ctx, db.ListItemIDsFirstSyncedParams{LibraryID: libraryID, UserID: t.userID, SyncID: syncID})
	if err != nil {
		return nil, fmt.Errorf("list first synced items: %w", err)
	}
	return ids, nil
}

// FinishLibrarySync ends the sync syncID of a library. It replaces the
// library's Plex collections with cols, a few to a transaction, and then in
// one short transaction soft-deletes the items the sync did not see, drops
// the collections it did not see, records the sync time and clears a gone
// mark. It returns how many items it soft-deleted. started is when the sync
// began, before it read anything from Plex; zero means now. Then it deletes
// the shared details rows the sync left unlinked and recounts the library's
// saved browse filters (RefreshLibraryFilters). No step holds the writer
// for long: other writes wait behind each one.
func (t *Tenant) FinishLibrarySync(ctx context.Context, libraryID, syncID string, started time.Time, cols []CatalogCollection) (removed int64, err error) {
	// Finding the items the sync did not see reads the whole library, so it
	// happens before the write transaction, on a read connection. No other
	// sync of the library runs meanwhile, and the update checks again.
	var unseen []string
	err = t.s.inReadTx(ctx, func(q *db.Queries) (err error) {
		unseen, err = q.ListUnseenItemIDs(ctx, db.ListUnseenItemIDsParams{LibraryID: libraryID, UserID: t.userID, SyncID: syncID})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("list unseen items: %w", err)
	}
	for chunk := range slices.Chunk(cols, collectionsPerTx) {
		err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
			for _, c := range chunk {
				if err := t.saveCollection(ctx, q, libraryID, syncID, c); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	err = t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		removed = 0
		now := t.s.nowMillis()
		startedAt := now
		if !started.IsZero() {
			startedAt = started.UnixMilli()
		}
		n, err := q.MarkLibrarySynced(ctx, db.MarkLibrarySyncedParams{
			Now: sql.NullInt64{Int64: now, Valid: true}, Started: sql.NullInt64{Int64: startedAt, Valid: true},
			LibraryID: libraryID, UserID: t.userID,
		})
		if err := rowsOrNotFound("finish library sync", n, err); err != nil {
			return err
		}
		for ids := range slices.Chunk(unseen, unseenItemsPerStatement) {
			n, err := q.SoftDeleteUnseenItems(ctx, db.SoftDeleteUnseenItemsParams{
				Now: sql.NullInt64{Int64: now, Valid: true}, LibraryID: libraryID, UserID: t.userID, SyncID: syncID, Ids: ids,
			})
			if err != nil {
				return fmt.Errorf("soft-delete unseen items: %w", err)
			}
			removed += n
		}
		_, err = q.DeleteUnseenCollections(ctx, db.DeleteUnseenCollectionsParams{LibraryID: libraryID, UserID: t.userID, SyncID: syncID})
		if err != nil {
			return fmt.Errorf("delete unseen collections: %w", err)
		}
		return nil
	})
	if err != nil {
		return removed, err
	}
	if err := t.s.dropUnlinkedItemDetails(ctx); err != nil {
		return removed, err
	}
	// Browse reads these counts; they wait for the sync to end, when the
	// library is whole again.
	return removed, t.RefreshLibraryFilters(ctx, libraryID)
}

// The end of a sync saves the library's Plex collections collectionsPerTx
// to a write transaction, so other writes get a turn in between, and
// soft-deletes unseen items unseenItemsPerStatement at a time.
const (
	collectionsPerTx        = 100
	unseenItemsPerStatement = 500
)

func (t *Tenant) saveCollection(ctx context.Context, q *db.Queries, libraryID, syncID string, c CatalogCollection) error {
	id, err := q.UpsertPlexCollection(ctx, db.UpsertPlexCollectionParams{
		ID: t.s.newID(), RatingKey: c.RatingKey, Title: c.Title, Subtype: c.Subtype, Smart: boolInt(c.Smart), SyncID: syncID,
		Now: t.s.nowMillis(), LibraryID: libraryID, UserID: t.userID,
	})
	if err != nil {
		return notFound("save plex collection", err)
	}
	if err := q.DeleteCollectionItems(ctx, db.DeleteCollectionItemsParams{CollectionID: id, UserID: t.userID}); err != nil {
		return fmt.Errorf("clear collection items: %w", err)
	}
	keys, err := json.Marshal(c.ItemRatingKeys)
	if err != nil {
		return fmt.Errorf("encode collection items: %w", err)
	}
	err = q.InsertCollectionItems(ctx, db.InsertCollectionItemsParams{
		CollectionID: id, RatingKeys: string(keys), LibraryID: libraryID, UserID: t.userID, SyncID: syncID,
	})
	if err != nil {
		return fmt.Errorf("save collection items: %w", err)
	}
	return nil
}

// DefaultItemChunk is how many items a whole-library read takes in each of
// its read transactions.
const DefaultItemChunk = 2000

// LibraryItems lists a library's items by title, soft-deleted ones included,
// with their GUIDs and facets. A foreign library has no items. It reads the
// library in chunks (EachLibraryItemChunk), so a sync can write meanwhile
// and each item's rows still come from one snapshot.
func (t *Tenant) LibraryItems(ctx context.Context, libraryID string) ([]LibraryItem, error) {
	var out []LibraryItem
	err := t.EachLibraryItemChunk(ctx, libraryID, func(chunk []LibraryItem) error {
		out = append(out, chunk...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b LibraryItem) int {
		return cmp.Or(strings.Compare(a.Title, b.Title), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// EachLibraryItemChunk calls fn with the library's items, soft-deleted ones
// included, with their GUIDs and facets, a chunk at a time in ID order.
// Each chunk is read in its own short read transaction, so a long read never
// holds the write-ahead log back, and fn may write between chunks. An item
// added meanwhile with an ID before the chunk being read is not seen. A
// foreign library has no items. An error from fn stops the read and is
// returned.
func (t *Tenant) EachLibraryItemChunk(ctx context.Context, libraryID string, fn func([]LibraryItem) error) error {
	size := t.s.itemChunk
	if size <= 0 {
		size = DefaultItemChunk
	}
	after := ""
	for {
		var chunk []LibraryItem
		err := t.s.inReadTx(ctx, func(q *db.Queries) error {
			rows, err := q.ListLibraryItemsAfter(ctx, db.ListLibraryItemsAfterParams{
				LibraryID: libraryID, UserID: t.userID, After: after, Chunk: int64(size),
			})
			if err != nil {
				return fmt.Errorf("list library items: %w", err)
			}
			chunk, err = t.withDetails(ctx, q, rows)
			return err
		})
		if err != nil {
			return err
		}
		if len(chunk) == 0 {
			return nil
		}
		after = chunk[len(chunk)-1].ID
		if err := fn(chunk); err != nil {
			return err
		}
		if len(chunk) < size {
			return nil
		}
	}
}

// LibraryItemsByID returns the library's items with these IDs, by title,
// soft-deleted ones included, with their GUIDs and facets. IDs of other
// libraries or users are left out.
func (t *Tenant) LibraryItemsByID(ctx context.Context, libraryID string, ids []string) ([]LibraryItem, error) {
	var out []LibraryItem
	err := t.s.inReadTx(ctx, func(q *db.Queries) error {
		rows, err := q.ListLibraryItemsByID(ctx, db.ListLibraryItemsByIDParams{LibraryID: libraryID, UserID: t.userID, Ids: ids})
		if err != nil {
			return fmt.Errorf("list library items by id: %w", err)
		}
		out, err = t.withDetails(ctx, q, rows)
		return err
	})
	return out, err
}

// withDetails returns rows as items with their facets and GUIDs, read with
// q, in the order of rows.
func (t *Tenant) withDetails(ctx context.Context, q *db.Queries, rows []db.LibraryItem) ([]LibraryItem, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]LibraryItem, len(rows))
	ids := make([]string, len(rows))
	byID := make(map[string]*LibraryItem, len(rows))
	for i, r := range rows {
		out[i] = itemFromRow(r)
		ids[i] = r.ID
		byID[r.ID] = &out[i]
	}
	facets, err := q.ListItemsFacets(ctx, db.ListItemsFacetsParams{UserID: t.userID, ItemIds: ids})
	if err != nil {
		return nil, fmt.Errorf("list item facets: %w", err)
	}
	for _, f := range facets {
		byID[f.ItemID].addFacet(f.Kind, f.Value)
	}
	guids, err := q.ListItemsGUIDs(ctx, db.ListItemsGUIDsParams{UserID: t.userID, ItemIds: ids})
	if err != nil {
		return nil, fmt.Errorf("list item guids: %w", err)
	}
	for _, g := range guids {
		byID[g.ItemID].GUIDs = append(byID[g.ItemID].GUIDs, g.Guid)
	}
	return out, nil
}

// PlexCollections lists a library's Plex collections by title, with their
// live members in Plex's order. A foreign library has none.
func (t *Tenant) PlexCollections(ctx context.Context, libraryID string) ([]PlexCollection, error) {
	rows, err := t.s.q.ListPlexCollections(ctx, db.ListPlexCollectionsParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list plex collections: %w", err)
	}
	members, err := t.s.q.ListLibraryCollectionMembers(ctx, db.ListLibraryCollectionMembersParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list collection members: %w", err)
	}
	keys := map[string][]string{}
	for _, m := range members {
		keys[m.CollectionID] = append(keys[m.CollectionID], m.RatingKey)
	}
	out := make([]PlexCollection, 0, len(rows))
	for _, r := range rows {
		out = append(out, PlexCollection{ID: r.ID, LibraryID: r.LibraryID, CatalogCollection: CatalogCollection{
			RatingKey: r.RatingKey, Title: r.Title, Subtype: r.Subtype, Smart: r.Smart != 0, ItemRatingKeys: keys[r.ID],
		}})
	}
	return out, nil
}

func libraryFromRow(r db.Library) Library {
	l := Library{
		ID: r.ID, ConnectionID: r.ConnectionID, SectionKey: r.SectionKey, Title: r.Title, MediaType: r.MediaType,
		Enabled: r.Enabled != 0, CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
	if r.SyncedAt.Valid {
		l.SyncedAt = fromMillis(r.SyncedAt.Int64)
	}
	if r.SyncStartedAt.Valid {
		l.SyncStartedAt = fromMillis(r.SyncStartedAt.Int64)
	}
	return l
}
