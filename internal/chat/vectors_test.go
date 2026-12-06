package chat

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// vectorCatalog serves one user's vectors and counts the loads.
type vectorCatalog struct {
	Catalog
	user  string
	embs  map[string][]store.ItemEmbedding // by fingerprint
	loads *atomic.Int32
	fail  bool
	gate  chan struct{} // if set, a load waits for it
}

func (c vectorCatalog) UserID() string { return c.user }

func (c vectorCatalog) Embeddings(_ context.Context, _, fingerprint string) ([]store.ItemEmbedding, error) {
	c.loads.Add(1)
	if c.gate != nil {
		<-c.gate
	}
	if c.fail {
		return nil, errors.New("disk on fire")
	}
	return slices.Clone(c.embs[fingerprint]), nil
}

func vecs(n int, v float32) []store.ItemEmbedding {
	out := make([]store.ItemEmbedding, n)
	for i := range out {
		out[i] = store.ItemEmbedding{ItemID: fmt.Sprint("item-", i), ContentHash: "h", Vector: []float32{v, float32(i)}}
	}
	return out
}

// A library's vectors load on the first search, serve every search within
// ten minutes of the last one, and are dropped after ten idle minutes; the
// next search loads them again.
func TestVectorsLoadReuseAndDropWhenIdle(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	v := &Vectors{Clock: func() time.Time { return now }}
	loads := &atomic.Int32{}
	cat := vectorCatalog{user: "u1", embs: map[string][]store.ItemEmbedding{"fp": vecs(3, 1)}, loads: loads}
	ready := store.EmbeddingIndex{ID: "idx-1", LibraryID: "lib-1", Fingerprint: "fp"}

	got, err := v.Embeddings(ctx, cat, ready)
	if err != nil || len(got) != 3 || loads.Load() != 1 {
		t.Fatalf("first search = %d vectors, %v after %d loads; want 3 after 1", len(got), err, loads.Load())
	}
	if got[0].ContentHash != "" {
		t.Errorf("kept content hash %q; only vectors are needed", got[0].ContentHash)
	}
	// Searches nine minutes apart keep it loaded.
	for range 3 {
		now = now.Add(9 * time.Minute)
		v.Sweep()
		if _, err := v.Embeddings(ctx, cat, ready); err != nil || loads.Load() != 1 {
			t.Fatalf("search after 9 minutes: %v after %d loads, want the loaded vectors", err, loads.Load())
		}
	}
	now = now.Add(10*time.Minute - time.Second)
	if v.Sweep(); v.Loaded() != 1 {
		t.Errorf("dropped before ten idle minutes")
	}
	now = now.Add(time.Second)
	if v.Sweep(); v.Loaded() != 0 {
		t.Errorf("still loaded after ten idle minutes")
	}
	if _, err := v.Embeddings(ctx, cat, ready); err != nil || loads.Load() != 2 {
		t.Errorf("search after the drop: %v after %d loads, want a second load", err, loads.Load())
	}
}

// A newly published index replaces the loaded one; a failed load is tried
// again on the next search; searches during a load share it.
func TestVectorsFollowTheReadyIndex(t *testing.T) {
	ctx := context.Background()
	v := &Vectors{}
	loads := &atomic.Int32{}
	cat := vectorCatalog{user: "u1", embs: map[string][]store.ItemEmbedding{"fp": vecs(3, 1), "fp2": vecs(5, 2)}, loads: loads}
	if _, err := v.Embeddings(ctx, cat, store.EmbeddingIndex{ID: "idx-1", LibraryID: "lib-1", Fingerprint: "fp"}); err != nil {
		t.Fatal(err)
	}
	got, err := v.Embeddings(ctx, cat, store.EmbeddingIndex{ID: "idx-2", LibraryID: "lib-1", Fingerprint: "fp2"})
	if err != nil || len(got) != 5 || got[0].Vector[0] != 2 || loads.Load() != 2 || v.Loaded() != 1 {
		t.Errorf("after a new index = %d vectors, %v, %d loads, %d loaded; want the new index's 5 in place of the old", len(got), err, loads.Load(), v.Loaded())
	}

	broken := cat
	broken.fail = true
	ready := store.EmbeddingIndex{ID: "idx-3", LibraryID: "lib-2", Fingerprint: "fp"}
	if _, err := v.Embeddings(ctx, broken, ready); err == nil {
		t.Fatal("a failed load returned no error")
	}
	if got, err := v.Embeddings(ctx, cat, ready); err != nil || len(got) != 3 {
		t.Errorf("search after a failed load = %d vectors, %v; want a new load", len(got), err)
	}

	loads.Store(0)
	slow := cat
	slow.gate = make(chan struct{})
	ready = store.EmbeddingIndex{ID: "idx-4", LibraryID: "lib-3", Fingerprint: "fp"}
	v.Warm(slow, ready)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if got, err := v.Embeddings(ctx, slow, ready); err != nil || len(got) != 3 {
				t.Errorf("search during a load = %d vectors, %v", len(got), err)
			}
		})
	}
	close(slow.gate)
	wg.Wait()
	if loads.Load() != 1 {
		t.Errorf("a warm-up and four searches made %d loads, want 1", loads.Load())
	}
}

// One user's loaded vectors are never served to another: each user's search
// loads through their own scope, which holds nothing of a foreign library.
func TestVectorsKeepEachUsersOwn(t *testing.T) {
	ctx := context.Background()
	a, b, _ := fixture(t)
	ready, err := a.tn.ReadyEmbeddingIndex(ctx, a.lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	v := &Vectors{}
	own, err := v.Embeddings(ctx, a.tn, ready)
	if err != nil || len(own) == 0 {
		t.Fatalf("owner's vectors = %d, %v", len(own), err)
	}
	// b names a's library and index, as a forged request would.
	if got, err := v.Embeddings(ctx, b.tn, ready); err != nil || len(got) != 0 {
		t.Errorf("another user's search of the cached library = %d vectors, %v; want none", len(got), err)
	}
	if v.Loaded() != 2 {
		t.Errorf("loaded = %d, want one entry per user", v.Loaded())
	}
}

// Search and similar items give the same cards with the vectors kept in
// memory as when each reads them.
func TestSearchWithVectorsMatchesWithout(t *testing.T) {
	a, _, _ := fixture(t)
	items, err := a.tn.LibraryItems(context.Background(), a.lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	cached := &Vectors{}
	for _, tc := range []struct {
		tool  Tool
		input func(*Session) string
	}{
		{SearchLibrary(), func(*Session) string { return fmt.Sprintf(`{"query":%q,"limit":8}`, document(items[3])) }},
		{SimilarItems(), func(s *Session) string { return fmt.Sprintf(`{"item":%d,"limit":8}`, s.Aliases.Alias(items[5].ID)) }},
	} {
		var cards []string
		for _, vectors := range []*Vectors{nil, cached, cached} {
			s := NewSession(a.tn, a.lib.ID, 200_000, nil)
			s.Embed = embedModel("fake-embed")
			s.Vectors = vectors
			got, errMsg := call[SearchResult](t, tc.tool, s, tc.input(s))
			if errMsg != "" || got.Cards == "" {
				t.Fatalf("%s = %+v, %q", tc.tool.Name, got, errMsg)
			}
			cards = append(cards, got.Cards)
		}
		if cards[1] != cards[0] || cards[2] != cards[0] {
			t.Errorf("%s with kept vectors differs:\nread: %s\nkept: %s\nkept again: %s", tc.tool.Name, cards[0], cards[1], cards[2])
		}
	}
}
