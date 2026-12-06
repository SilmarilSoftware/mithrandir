package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// Embedding index states. A library has at most one index in each.
const (
	EmbeddingIndexBuilding = "building"
	EmbeddingIndexReady    = "ready"
)

// EmbeddingIndex is a library's semantic index for one embedding model,
// named by its fingerprint. ReadyAt is zero until it is published.
type EmbeddingIndex struct {
	ID, LibraryID, Fingerprint, State string
	ItemsTotal, ItemsEmbedded         int
	ReadyAt, CreatedAt, UpdatedAt     time.Time
}

// ItemEmbedding is one item's vector and the hash of the document it was
// made from. DetailsID is the item's LibraryItem.DetailsID when its document
// was read: a save is for those details, and is dropped if a sync has given
// the item others since. Embeddings leaves it zero.
type ItemEmbedding struct {
	ItemID, ContentHash string
	DetailsID           int64
	Vector              []float32
}

// StaleEmbeddingItems returns, sorted, the library's live items whose
// details have no vector for the model of fingerprint, and how many live
// items the library has. A vector belongs to an item's details, not to the
// item (ADR 0037), so an item is not stale when another user's index, or
// another of this user's items, has embedded the same details. A foreign
// library has no items.
func (t *Tenant) StaleEmbeddingItems(ctx context.Context, libraryID, fingerprint string) (stale []string, live int, err error) {
	err = t.s.inReadTx(ctx, func(q *db.Queries) error {
		n, err := q.CountLiveItems(ctx, db.CountLiveItemsParams{LibraryID: libraryID, UserID: t.userID})
		if err != nil {
			return fmt.Errorf("count live items: %w", err)
		}
		live = int(n)
		stale, err = q.ListItemsWithoutVector(ctx, db.ListItemsWithoutVectorParams{
			LibraryID: libraryID, UserID: t.userID, Fingerprint: fingerprint,
		})
		if err != nil {
			return fmt.Errorf("list items without a vector: %w", err)
		}
		return nil
	})
	return stale, live, err
}

// StartEmbeddingIndex marks the library's index for fingerprint as building,
// with total items, of which embedded already have a current embedding, and
// returns it. It replaces an index already building and leaves the ready
// index in place.
func (t *Tenant) StartEmbeddingIndex(ctx context.Context, libraryID, fingerprint string, total, embedded int) (EmbeddingIndex, error) {
	id := t.s.newID()
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if err := q.DeleteEmbeddingIndexInState(ctx, db.DeleteEmbeddingIndexInStateParams{
			LibraryID: libraryID, UserID: t.userID, State: EmbeddingIndexBuilding,
		}); err != nil {
			return fmt.Errorf("drop building index: %w", err)
		}
		n, err := q.CreateEmbeddingIndex(ctx, db.CreateEmbeddingIndexParams{
			ID: id, Fingerprint: fingerprint, ItemsTotal: int64(total), ItemsEmbedded: int64(embedded), Now: t.s.nowMillis(),
			LibraryID: libraryID, UserID: t.userID,
		})
		return rowsOrNotFound("start embedding index", n, err)
	})
	if err != nil {
		return EmbeddingIndex{}, err
	}
	return t.embeddingIndex(ctx, t.s.q, id)
}

// ReuseEmbeddings is for items of a building index whose details changed
// but whose document may not have: batch names each item, the details its
// document was read from and the document's hash, without a vector. Where
// the vector search still reads for the item was made from the same
// document, the item's new details get a copy of it. It counts those items
// as embedded and returns the indexes into batch of the items that still
// have no vector and must be embedded. An index that is not building is
// ErrNotFound.
func (t *Tenant) ReuseEmbeddings(ctx context.Context, indexID string, batch []ItemEmbedding) (missing []int, err error) {
	refs := make([][]any, len(batch))
	ids := make([]string, len(batch))
	for i, e := range batch {
		refs[i], ids[i] = []any{e.ItemID, e.DetailsID, e.ContentHash}, e.ItemID
	}
	arg, err := json.Marshal(refs)
	if err != nil {
		return nil, fmt.Errorf("encode embeddings to reuse: %w", err)
	}
	err = t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		missing = nil
		idx, err := t.buildingIndex(ctx, q, indexID)
		if err != nil {
			return err
		}
		now := t.s.nowMillis()
		if err := q.CopyIndexedItemVectors(ctx, db.CopyIndexedItemVectorsParams{
			Now: now, Refs: string(arg), Fingerprint: idx.Fingerprint, LibraryID: idx.LibraryID, UserID: t.userID,
		}); err != nil {
			return fmt.Errorf("copy vectors: %w", err)
		}
		without, err := q.ListItemsMissingVector(ctx, db.ListItemsMissingVectorParams{
			LibraryID: idx.LibraryID, UserID: t.userID, Ids: ids, Fingerprint: idx.Fingerprint,
		})
		if err != nil {
			return fmt.Errorf("list items missing a vector: %w", err)
		}
		for i, e := range batch {
			if slices.Contains(without, e.ItemID) {
				missing = append(missing, i)
			}
		}
		if len(missing) == len(batch) {
			return nil
		}
		n, err := q.AddEmbeddingIndexProgress(ctx, db.AddEmbeddingIndexProgressParams{
			Embedded: int64(len(batch) - len(missing)), Now: now, ID: indexID, UserID: t.userID,
		})
		return rowsOrNotFound("count embeddings", n, err)
	})
	return missing, err
}

// SaveEmbeddings saves a batch of vectors for a building index and counts
// them as embedded, in one transaction. A vector is saved to the details
// its item links to and is then every user's vector for those details; one
// they already have is kept. An item a sync has given other details since
// its document was read (DetailsID) saves nothing: its next index run
// embeds it. A batch with an item outside the index's library saves
// nothing and returns ErrNotFound, as does an index that is not building.
func (t *Tenant) SaveEmbeddings(ctx context.Context, indexID string, batch []ItemEmbedding) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		idx, err := t.buildingIndex(ctx, q, indexID)
		if err != nil {
			return err
		}
		ids := make([]string, len(batch))
		for i, e := range batch {
			ids[i] = e.ItemID
		}
		if len(ids) > 0 {
			links, err := q.ListItemDetailsLinks(ctx, db.ListItemDetailsLinksParams{LibraryID: idx.LibraryID, UserID: t.userID, Ids: ids})
			if err != nil {
				return fmt.Errorf("read item details: %w", err)
			}
			slices.Sort(ids)
			if len(links) != len(slices.Compact(ids)) {
				return fmt.Errorf("save embedding: %w", ErrNotFound)
			}
		}
		now := t.s.nowMillis()
		for _, e := range batch {
			err := q.InsertItemVector(ctx, db.InsertItemVectorParams{
				Fingerprint: idx.Fingerprint, ContentHash: e.ContentHash, Vector: encodeVector(e.Vector), Now: now,
				ItemID: e.ItemID, LibraryID: idx.LibraryID, UserID: t.userID, DetailsID: e.DetailsID,
			})
			if err != nil {
				return fmt.Errorf("save embedding: %w", err)
			}
		}
		n, err := q.AddEmbeddingIndexProgress(ctx, db.AddEmbeddingIndexProgressParams{
			Embedded: int64(len(batch)), Now: now, ID: indexID, UserID: t.userID,
		})
		return rowsOrNotFound("count embeddings", n, err)
	})
}

// PublishEmbeddingIndex makes a building index the library's ready index in
// one transaction, dropping the old ready index. From then on search reads,
// for each live item, the vector of its current details where the model
// has one; an item whose details changed during the run keeps the vector
// it had. The vectors of soft-deleted items that nothing else uses go, and
// then the shared rows the publish left unused. An index that is not
// building is ErrNotFound.
func (t *Tenant) PublishEmbeddingIndex(ctx context.Context, indexID string) (EmbeddingIndex, error) {
	newModel := false
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		idx, err := t.buildingIndex(ctx, q, indexID)
		if err != nil {
			return err
		}
		old, err := q.GetReadyEmbeddingIndex(ctx, db.GetReadyEmbeddingIndexParams{LibraryID: idx.LibraryID, UserID: t.userID})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read ready index: %w", err)
		}
		newModel = err == nil && old.Fingerprint != idx.Fingerprint
		if err := q.DeleteEmbeddingIndexInState(ctx, db.DeleteEmbeddingIndexInStateParams{
			LibraryID: idx.LibraryID, UserID: t.userID, State: EmbeddingIndexReady,
		}); err != nil {
			return fmt.Errorf("drop ready index: %w", err)
		}
		n, err := q.PublishEmbeddingIndex(ctx, db.PublishEmbeddingIndexParams{Now: t.s.nowMillis(), ID: indexID, UserID: t.userID})
		if err := rowsOrNotFound("publish embedding index", n, err); err != nil {
			return err
		}
		if err := q.ReleaseIndexedItems(ctx, db.ReleaseIndexedItemsParams{
			LibraryID: idx.LibraryID, UserID: t.userID, Fingerprint: idx.Fingerprint,
		}); err != nil {
			return fmt.Errorf("release indexed items: %w", err)
		}
		if err := q.DeleteDeletedItemVectors(ctx, db.DeleteDeletedItemVectorsParams{LibraryID: idx.LibraryID, UserID: t.userID}); err != nil {
			return fmt.Errorf("drop deleted items' vectors: %w", err)
		}
		return nil
	})
	if err != nil {
		return EmbeddingIndex{}, err
	}
	if newModel {
		if _, err := t.s.q.DeleteUnusedItemVectors(ctx); err != nil {
			return EmbeddingIndex{}, fmt.Errorf("delete unused vectors: %w", err)
		}
	}
	if err := t.s.dropUnlinkedItemDetails(ctx); err != nil {
		return EmbeddingIndex{}, err
	}
	return t.embeddingIndex(ctx, t.s.q, indexID)
}

// ReadyEmbeddingIndex returns the library's published index, or ErrNotFound.
func (t *Tenant) ReadyEmbeddingIndex(ctx context.Context, libraryID string) (EmbeddingIndex, error) {
	row, err := t.s.q.GetReadyEmbeddingIndex(ctx, db.GetReadyEmbeddingIndexParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return EmbeddingIndex{}, notFound("ready embedding index", err)
	}
	return embeddingIndexFromRow(row), nil
}

// BuildingEmbeddingIndex returns the library's index that a run is building,
// or left half built when it failed, or ErrNotFound.
func (t *Tenant) BuildingEmbeddingIndex(ctx context.Context, libraryID string) (EmbeddingIndex, error) {
	row, err := t.s.q.GetEmbeddingIndexInState(ctx, db.GetEmbeddingIndexInStateParams{
		LibraryID: libraryID, UserID: t.userID, State: EmbeddingIndexBuilding,
	})
	if err != nil {
		return EmbeddingIndex{}, notFound("building embedding index", err)
	}
	return embeddingIndexFromRow(row), nil
}

// Embeddings returns the vectors search reads for the library's live items
// for the model of fingerprint, by item ID: those of each item's details
// or, for an item a sync has moved to other details since, of the details
// it had before, until an index is published. A library with no ready
// index for the model has none, and neither has a foreign library.
func (t *Tenant) Embeddings(ctx context.Context, libraryID, fingerprint string) ([]ItemEmbedding, error) {
	rows, err := t.s.q.ListLibraryEmbeddings(ctx, db.ListLibraryEmbeddingsParams{
		LibraryID: libraryID, UserID: t.userID, Fingerprint: fingerprint,
	})
	if err != nil {
		return nil, fmt.Errorf("list embeddings: %w", err)
	}
	out := make([]ItemEmbedding, len(rows))
	for i, r := range rows {
		out[i] = ItemEmbedding{ItemID: r.ItemID, ContentHash: r.ContentHash, Vector: decodeVector(r.Vector)}
	}
	slices.SortFunc(out, func(a, b ItemEmbedding) int { return strings.Compare(a.ItemID, b.ItemID) })
	return out, nil
}

func (t *Tenant) embeddingIndex(ctx context.Context, q *db.Queries, id string) (EmbeddingIndex, error) {
	row, err := q.GetEmbeddingIndex(ctx, db.GetEmbeddingIndexParams{ID: id, UserID: t.userID})
	if err != nil {
		return EmbeddingIndex{}, notFound("embedding index", err)
	}
	return embeddingIndexFromRow(row), nil
}

func (t *Tenant) buildingIndex(ctx context.Context, q *db.Queries, id string) (EmbeddingIndex, error) {
	idx, err := t.embeddingIndex(ctx, q, id)
	if err != nil {
		return EmbeddingIndex{}, err
	}
	if idx.State != EmbeddingIndexBuilding {
		return EmbeddingIndex{}, ErrNotFound
	}
	return idx, nil
}

func embeddingIndexFromRow(r db.LibraryEmbeddingIndex) EmbeddingIndex {
	idx := EmbeddingIndex{
		ID: r.ID, LibraryID: r.LibraryID, Fingerprint: r.Fingerprint, State: r.State,
		ItemsTotal: int(r.ItemsTotal), ItemsEmbedded: int(r.ItemsEmbedded),
		CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
	if r.ReadyAt.Valid {
		idx.ReadyAt = fromMillis(r.ReadyAt.Int64)
	}
	return idx
}

// encodeVector stores floats as little-endian float32, the format sqlite-vec
// reads.
func encodeVector(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

func decodeVector(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v
}
