package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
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
// made from.
type ItemEmbedding struct {
	ItemID, ContentHash string
	Vector              []float32
}

// StaleEmbeddingItems returns, sorted, the items of hashes (item ID to
// content hash) that have no embedding for fingerprint in the library or
// whose stored hash differs. Items of a foreign library are all stale, since
// nothing of it is visible.
func (t *Tenant) StaleEmbeddingItems(ctx context.Context, libraryID, fingerprint string, hashes map[string]string) ([]string, error) {
	rows, err := t.s.q.ListEmbeddingHashes(ctx, db.ListEmbeddingHashesParams{
		LibraryID: libraryID, UserID: t.userID, Fingerprint: fingerprint,
	})
	if err != nil {
		return nil, fmt.Errorf("list embedding hashes: %w", err)
	}
	stored := make(map[string]string, len(rows))
	for _, r := range rows {
		stored[r.ItemID] = r.ContentHash
	}
	var out []string
	for id, h := range hashes {
		if stored[id] != h {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out, nil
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

// SaveEmbeddings upserts a batch of embeddings for a building index and
// counts them as embedded, in one transaction. A batch with an item outside
// the index's library saves nothing and returns ErrNotFound, as does an
// index that is not building.
func (t *Tenant) SaveEmbeddings(ctx context.Context, indexID string, batch []ItemEmbedding) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		idx, err := t.buildingIndex(ctx, q, indexID)
		if err != nil {
			return err
		}
		now := t.s.nowMillis()
		for _, e := range batch {
			n, err := q.UpsertItemEmbedding(ctx, db.UpsertItemEmbeddingParams{
				Fingerprint: idx.Fingerprint, ContentHash: e.ContentHash, Vector: encodeVector(e.Vector), Now: now,
				ItemID: e.ItemID, LibraryID: idx.LibraryID, UserID: t.userID,
			})
			if err := rowsOrNotFound("save embedding", n, err); err != nil {
				return err
			}
		}
		n, err := q.AddEmbeddingIndexProgress(ctx, db.AddEmbeddingIndexProgressParams{
			Embedded: int64(len(batch)), Now: now, ID: indexID, UserID: t.userID,
		})
		return rowsOrNotFound("count embeddings", n, err)
	})
}

// PublishEmbeddingIndex makes a building index the library's ready index in
// one transaction, dropping the old ready index, the library's embeddings
// for any other fingerprint and those of its soft-deleted items. An index
// that is not building is ErrNotFound.
func (t *Tenant) PublishEmbeddingIndex(ctx context.Context, indexID string) (EmbeddingIndex, error) {
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		idx, err := t.buildingIndex(ctx, q, indexID)
		if err != nil {
			return err
		}
		if err := q.DeleteEmbeddingIndexInState(ctx, db.DeleteEmbeddingIndexInStateParams{
			LibraryID: idx.LibraryID, UserID: t.userID, State: EmbeddingIndexReady,
		}); err != nil {
			return fmt.Errorf("drop ready index: %w", err)
		}
		n, err := q.PublishEmbeddingIndex(ctx, db.PublishEmbeddingIndexParams{Now: t.s.nowMillis(), ID: indexID, UserID: t.userID})
		if err := rowsOrNotFound("publish embedding index", n, err); err != nil {
			return err
		}
		if err := q.DeleteOtherFingerprintEmbeddings(ctx, db.DeleteOtherFingerprintEmbeddingsParams{
			UserID: t.userID, Fingerprint: idx.Fingerprint, LibraryID: idx.LibraryID,
		}); err != nil {
			return fmt.Errorf("drop old embeddings: %w", err)
		}
		if err := q.DeleteDeletedItemEmbeddings(ctx, db.DeleteDeletedItemEmbeddingsParams{
			UserID: t.userID, LibraryID: idx.LibraryID,
		}); err != nil {
			return fmt.Errorf("drop deleted items' embeddings: %w", err)
		}
		return nil
	})
	if err != nil {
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

// Embeddings returns the vectors of the library's live items for the model
// of fingerprint, by item ID. A foreign library has none.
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
