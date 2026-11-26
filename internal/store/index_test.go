package store

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"testing"
)

func storedVector(t *testing.T, s *Store, itemID, fingerprint string) []float32 {
	t.Helper()
	var b []byte
	err := s.db.QueryRow(`SELECT vector FROM library_item_embeddings WHERE item_id = ? AND fingerprint = ?`,
		itemID, fingerprint).Scan(&b)
	if err != nil {
		t.Fatalf("read vector of %s: %v", itemID, err)
	}
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

func TestEmbeddingIndexBuildsAndPublishes(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta", "Gamma")
	hashes := map[string]string{items[0]: "h0", items[1]: "h1", items[2]: "h2"}

	stale, err := tn.StaleEmbeddingItems(ctx, lib.ID, "fp-a", hashes)
	if err != nil || !slices.Equal(stale, items) {
		t.Fatalf("StaleEmbeddingItems on an empty index = %v, %v; want all items", stale, err)
	}
	if _, err := tn.ReadyEmbeddingIndex(ctx, lib.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ReadyEmbeddingIndex before publish = %v, want ErrNotFound", err)
	}

	idx, err := tn.StartEmbeddingIndex(ctx, lib.ID, "fp-a", 3, 0)
	if err != nil || idx.State != EmbeddingIndexBuilding || idx.ItemsTotal != 3 || idx.LibraryID != lib.ID {
		t.Fatalf("StartEmbeddingIndex = %+v, %v", idx, err)
	}
	// Each batch is saved as it returns.
	if err := tn.SaveEmbeddings(ctx, idx.ID, []ItemEmbedding{
		{ItemID: items[0], ContentHash: "h0", Vector: []float32{1, 0.5}},
		{ItemID: items[1], ContentHash: "h1", Vector: []float32{-2, 0}},
	}); err != nil {
		t.Fatal(err)
	}
	if got := storedVector(t, s, items[0], "fp-a"); !slices.Equal(got, []float32{1, 0.5}) {
		t.Errorf("stored vector = %v", got)
	}
	stale, err = tn.StaleEmbeddingItems(ctx, lib.ID, "fp-a", hashes)
	if err != nil || !slices.Equal(stale, items[2:]) {
		t.Fatalf("StaleEmbeddingItems after one batch = %v, %v; want only the third item", stale, err)
	}
	if err := tn.SaveEmbeddings(ctx, idx.ID, []ItemEmbedding{{ItemID: items[2], ContentHash: "h2", Vector: []float32{3}}}); err != nil {
		t.Fatal(err)
	}

	// Until it is published the library has no ready index.
	if _, err := tn.ReadyEmbeddingIndex(ctx, lib.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ReadyEmbeddingIndex while building = %v, want ErrNotFound", err)
	}
	ready, err := tn.PublishEmbeddingIndex(ctx, idx.ID)
	if err != nil || ready.State != EmbeddingIndexReady || ready.ItemsEmbedded != 3 || ready.ReadyAt.IsZero() {
		t.Fatalf("PublishEmbeddingIndex = %+v, %v", ready, err)
	}
	if got, err := tn.ReadyEmbeddingIndex(ctx, lib.ID); err != nil || got != ready {
		t.Fatalf("ReadyEmbeddingIndex = %+v, %v; want %+v", got, err, ready)
	}
	if _, err := tn.PublishEmbeddingIndex(ctx, idx.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("publishing a ready index again = %v, want ErrNotFound", err)
	}
	got, err := tn.Embeddings(ctx, lib.ID, "fp-a")
	if err != nil || len(got) != 3 {
		t.Fatalf("Embeddings = %+v, %v; want the three items", got, err)
	}
	for _, e := range got {
		if e.ItemID == items[1] && (e.ContentHash != "h1" || !slices.Equal(e.Vector, []float32{-2, 0})) {
			t.Errorf("embedding of the second item = %+v", e)
		}
	}
	if got, _ := tn.Embeddings(ctx, lib.ID, "fp-b"); len(got) != 0 {
		t.Errorf("Embeddings for another model = %+v, want none", got)
	}

	// A changed document or a new model makes items stale again.
	hashes[items[1]] = "h1-changed"
	if stale, _ := tn.StaleEmbeddingItems(ctx, lib.ID, "fp-a", hashes); !slices.Equal(stale, items[1:2]) {
		t.Errorf("stale after a changed hash = %v", stale)
	}
	if stale, _ := tn.StaleEmbeddingItems(ctx, lib.ID, "fp-b", hashes); !slices.Equal(stale, items) {
		t.Errorf("stale for a new fingerprint = %v", stale)
	}
}

func TestEmbeddingIndexKeepsReadyIndexUntilNewOnePublishes(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta")
	build := func(fp string, vec float32) EmbeddingIndex {
		t.Helper()
		idx, err := tn.StartEmbeddingIndex(ctx, lib.ID, fp, len(items), 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range items {
			if err := tn.SaveEmbeddings(ctx, idx.ID, []ItemEmbedding{{ItemID: id, ContentHash: "h", Vector: []float32{vec}}}); err != nil {
				t.Fatal(err)
			}
		}
		return idx
	}
	first := build("fp-a", 1)
	if _, err := tn.PublishEmbeddingIndex(ctx, first.ID); err != nil {
		t.Fatal(err)
	}

	// A new model builds beside the ready index, which stays readable.
	second := build("fp-b", 2)
	if got, err := tn.ReadyEmbeddingIndex(ctx, lib.ID); err != nil || got.ID != first.ID {
		t.Fatalf("ReadyEmbeddingIndex while fp-b builds = %+v, %v; want the fp-a index", got, err)
	}
	if got := storedVector(t, s, items[0], "fp-a"); !slices.Equal(got, []float32{1}) {
		t.Errorf("fp-a vector while fp-b builds = %v", got)
	}
	// Starting again replaces the building index, not the ready one.
	restarted, err := tn.StartEmbeddingIndex(ctx, lib.ID, "fp-b", 0, 0)
	if err != nil || restarted.ID == second.ID {
		t.Fatalf("restart = %+v, %v", restarted, err)
	}
	if err := tn.SaveEmbeddings(ctx, second.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("saving to a replaced index = %v, want ErrNotFound", err)
	}

	got, err := tn.PublishEmbeddingIndex(ctx, restarted.ID)
	if err != nil || got.Fingerprint != "fp-b" {
		t.Fatalf("publish fp-b = %+v, %v", got, err)
	}
	if ready, _ := tn.ReadyEmbeddingIndex(ctx, lib.ID); ready.ID != restarted.ID {
		t.Errorf("ready index = %+v, want the fp-b index", ready)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM library_item_embeddings WHERE fingerprint = 'fp-a'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("fp-a embeddings left after publishing fp-b = %d, %v", n, err)
	}
	if got := storedVector(t, s, items[1], "fp-b"); !slices.Equal(got, []float32{2}) {
		t.Errorf("fp-b vector = %v", got)
	}
}

func TestEmbeddingIndexIsScopedToItsOwner(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleMember)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha")
	otherLib, otherItems := mustLibraryItems(t, other, "conn-b", "Omega")

	idx, err := tn.StartEmbeddingIndex(ctx, lib.ID, "fp", 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := tn.SaveEmbeddings(ctx, idx.ID, []ItemEmbedding{{ItemID: items[0], ContentHash: "h", Vector: []float32{1}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.PublishEmbeddingIndex(ctx, idx.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := other.StartEmbeddingIndex(ctx, lib.ID, "fp", 1, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("start on another user's library = %v, want ErrNotFound", err)
	}
	if _, err := other.ReadyEmbeddingIndex(ctx, lib.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user reads the ready index: %v", err)
	}
	if _, err := other.PublishEmbeddingIndex(ctx, idx.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user publishes the index: %v", err)
	}
	if got, err := other.Embeddings(ctx, lib.ID, "fp"); err != nil || len(got) != 0 {
		t.Errorf("another user reads the embeddings: %+v, %v", got, err)
	}
	if stale, err := other.StaleEmbeddingItems(ctx, lib.ID, "fp", map[string]string{items[0]: "h"}); err != nil || len(stale) != 1 {
		t.Errorf("another user sees stored hashes: stale = %v, %v", stale, err)
	}

	// Embedding a foreign item, or an item from another library, saves
	// nothing from the batch.
	otherIdx, err := other.StartEmbeddingIndex(ctx, otherLib.ID, "fp", 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	batch := []ItemEmbedding{
		{ItemID: otherItems[0], ContentHash: "h", Vector: []float32{1}},
		{ItemID: items[0], ContentHash: "h", Vector: []float32{9}},
	}
	if err := other.SaveEmbeddings(ctx, otherIdx.ID, batch); !errors.Is(err, ErrNotFound) {
		t.Errorf("save with a foreign item = %v, want ErrNotFound", err)
	}
	if err := tn.SaveEmbeddings(ctx, otherIdx.ID, batch[1:]); !errors.Is(err, ErrNotFound) {
		t.Errorf("save to another user's index = %v, want ErrNotFound", err)
	}
	if stale, _ := other.StaleEmbeddingItems(ctx, otherLib.ID, "fp", map[string]string{otherItems[0]: "h"}); len(stale) != 1 {
		t.Errorf("the failed batch saved an embedding: stale = %v", stale)
	}
	if got := storedVector(t, s, items[0], "fp"); !slices.Equal(got, []float32{1}) {
		t.Errorf("owner's vector = %v after a foreign save", got)
	}
}
