package store

import (
	"context"
	"encoding/binary"
	"errors"
	"maps"
	"math"
	"slices"
	"testing"
	"time"
)

// storedVector returns the vector stored for the details the item links
// to, published or not.
func storedVector(t *testing.T, s *Store, itemID, fingerprint string) []float32 {
	t.Helper()
	var b []byte
	err := s.db.QueryRow(`SELECT v.vector FROM library_items i JOIN item_vectors v ON v.details_id = i.details_id
		WHERE i.id = ? AND v.fingerprint = ?`, itemID, fingerprint).Scan(&b)
	if err != nil {
		t.Fatalf("read vector of %s: %v", itemID, err)
	}
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

// embeddingOf returns an embedding to save for the item, for the details
// it links to now.
func embeddingOf(t *testing.T, tn *Tenant, libraryID, itemID, contentHash string, vector ...float32) ItemEmbedding {
	t.Helper()
	items, err := tn.LibraryItemsByID(context.Background(), libraryID, []string{itemID})
	if err != nil {
		t.Fatal(err)
	}
	e := ItemEmbedding{ItemID: itemID, ContentHash: contentHash, Vector: vector}
	if len(items) == 1 { // An item of another library or user has no details to name.
		e.DetailsID = items[0].DetailsID
	}
	return e
}

// staleItems is StaleEmbeddingItems without the live count.
func staleItems(t *testing.T, tn *Tenant, libraryID, fingerprint string) []string {
	t.Helper()
	stale, _, err := tn.StaleEmbeddingItems(context.Background(), libraryID, fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	return stale
}

// vectorRows counts the stored vectors of every user together for a model.
func vectorRows(t *testing.T, s *Store, fingerprint string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM item_vectors WHERE fingerprint = ?`, fingerprint).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEmbeddingIndexBuildsAndPublishes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta", "Gamma")

	stale, live, err := tn.StaleEmbeddingItems(ctx, lib.ID, "fp-a")
	if err != nil || !slices.Equal(stale, items) || live != 3 {
		t.Fatalf("StaleEmbeddingItems on an empty index = %v of %d, %v; want all three items", stale, live, err)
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
		embeddingOf(t, tn, lib.ID, items[0], "h0", 1, 0.5),
		embeddingOf(t, tn, lib.ID, items[1], "h1", -2, 0),
	}); err != nil {
		t.Fatal(err)
	}
	if got := storedVector(t, s, items[0], "fp-a"); !slices.Equal(got, []float32{1, 0.5}) {
		t.Errorf("stored vector = %v", got)
	}
	if stale := staleItems(t, tn, lib.ID, "fp-a"); !slices.Equal(stale, items[2:]) {
		t.Fatalf("StaleEmbeddingItems after one batch = %v; want only the third item", stale)
	}
	if err := tn.SaveEmbeddings(ctx, idx.ID, []ItemEmbedding{embeddingOf(t, tn, lib.ID, items[2], "h2", 3)}); err != nil {
		t.Fatal(err)
	}

	// Search reads nothing of an index until it is published.
	if got, err := tn.Embeddings(ctx, lib.ID, "fp-a"); err != nil || len(got) != 0 {
		t.Fatalf("Embeddings while building = %+v, %v; want none", got, err)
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

	// Changed details or a new model make items stale again.
	syncAll(t, tn, lib.ID, "sync-2",
		CatalogItem{RatingKey: "a", MediaType: "movie", Title: "Alpha"},
		CatalogItem{RatingKey: "b", MediaType: "movie", Title: "Beta", Summary: "Changed."},
		CatalogItem{RatingKey: "c", MediaType: "movie", Title: "Gamma"})
	if stale := staleItems(t, tn, lib.ID, "fp-a"); !slices.Equal(stale, items[1:2]) {
		t.Errorf("stale after a changed summary = %v, want the second item", stale)
	}
	if stale := staleItems(t, tn, lib.ID, "fp-b"); !slices.Equal(stale, items) {
		t.Errorf("stale for a new fingerprint = %v", stale)
	}
}

func TestEmbeddingIndexKeepsReadyIndexUntilNewOnePublishes(t *testing.T) {
	t.Parallel()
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
			if err := tn.SaveEmbeddings(ctx, idx.ID, []ItemEmbedding{embeddingOf(t, tn, lib.ID, id, "h", vec)}); err != nil {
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
	if n := vectorRows(t, s, "fp-a"); n != 0 {
		t.Errorf("fp-a vectors left after publishing fp-b = %d", n)
	}
	if got := storedVector(t, s, items[1], "fp-b"); !slices.Equal(got, []float32{2}) {
		t.Errorf("fp-b vector = %v", got)
	}
}

func TestEmbeddingIndexIsScopedToItsOwner(t *testing.T) {
	t.Parallel()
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
	if err := tn.SaveEmbeddings(ctx, idx.ID, []ItemEmbedding{embeddingOf(t, tn, lib.ID, items[0], "h", 1)}); err != nil {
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
	if stale, live, err := other.StaleEmbeddingItems(ctx, lib.ID, "fp"); err != nil || len(stale) != 0 || live != 0 {
		t.Errorf("another user sees the library's items: stale = %v of %d, %v", stale, live, err)
	}

	// Embedding a foreign item, or an item from another library, saves
	// nothing from the batch.
	otherIdx, err := other.StartEmbeddingIndex(ctx, otherLib.ID, "fp", 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	batch := []ItemEmbedding{
		embeddingOf(t, other, otherLib.ID, otherItems[0], "h", 1),
		embeddingOf(t, tn, lib.ID, items[0], "h", 9),
	}
	if err := other.SaveEmbeddings(ctx, otherIdx.ID, batch); !errors.Is(err, ErrNotFound) {
		t.Errorf("save with a foreign item = %v, want ErrNotFound", err)
	}
	if err := tn.SaveEmbeddings(ctx, otherIdx.ID, batch[1:]); !errors.Is(err, ErrNotFound) {
		t.Errorf("save to another user's index = %v, want ErrNotFound", err)
	}
	if stale := staleItems(t, other, otherLib.ID, "fp"); len(stale) != 1 {
		t.Errorf("the failed batch saved an embedding: stale = %v", stale)
	}
	if got := storedVector(t, s, items[0], "fp"); !slices.Equal(got, []float32{1}) {
		t.Errorf("owner's vector = %v after a foreign save", got)
	}
}

// buildIndex embeds the library's items that have no vector for the model
// with vec, and publishes the index.
// waitingItems counts the items that keep earlier details for search until
// an index is published.
func waitingItems(t *testing.T, s *Store) (n int) {
	t.Helper()
	if err := s.db.QueryRowContext(context.Background(),
		`SELECT count(*) FROM library_items WHERE indexed_details_id IS NOT NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func buildIndex(t *testing.T, tn *Tenant, libraryID, fingerprint string, vec float32) (embedded int) {
	t.Helper()
	ctx := context.Background()
	stale, live, err := tn.StaleEmbeddingItems(ctx, libraryID, fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := tn.StartEmbeddingIndex(ctx, libraryID, fingerprint, live, live-len(stale))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range stale {
		if err := tn.SaveEmbeddings(ctx, idx.ID, []ItemEmbedding{embeddingOf(t, tn, libraryID, id, "doc-"+id, vec)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tn.PublishEmbeddingIndex(ctx, idx.ID); err != nil {
		t.Fatal(err)
	}
	return len(stale)
}

// searched returns the vector search reads for each of the library's items,
// by title.
func searched(t *testing.T, tn *Tenant, libraryID, fingerprint string) map[string]float32 {
	t.Helper()
	ctx := context.Background()
	embs, err := tn.Embeddings(ctx, libraryID, fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	items, err := tn.LibraryItems(ctx, libraryID)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]string{}
	for _, it := range items {
		titles[it.ID] = it.Title
	}
	out := map[string]float32{}
	for _, e := range embs {
		out[titles[e.ItemID]] = e.Vector[0]
	}
	return out
}

// The second user of a server embeds nothing: their items link to details
// the first user's index already embedded. They still read vectors only
// for their own items.
func TestVectorsAreStoredOncePerDetails(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	a, b, libA, libB := twoUsersOneServer(t, s)
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha"}
	beta := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"}
	hidden := CatalogItem{RatingKey: "12", MediaType: "movie", Title: "Hidden"}
	syncAll(t, a, libA.ID, "sync-a1", alpha, beta, hidden)
	if n := buildIndex(t, a, libA.ID, "fp", 1); n != 3 {
		t.Fatalf("a embedded %d items, want 3", n)
	}

	syncAll(t, b, libB.ID, "sync-b1", alpha, beta)
	if got := searched(t, b, libB.ID, "fp"); len(got) != 0 {
		t.Errorf("b searches %v before publishing an index, want nothing", got)
	}
	if n := buildIndex(t, b, libB.ID, "fp", 2); n != 0 {
		t.Errorf("b embedded %d items, want none: a's index embedded the same details", n)
	}
	if got, want := searched(t, b, libB.ID, "fp"), map[string]float32{"Alpha": 1, "Beta": 1}; !maps.Equal(got, want) {
		t.Errorf("b searches %v, want %v: the two films Plex shows b", got, want)
	}
	if n := vectorRows(t, s, "fp"); n != 3 {
		t.Errorf("stored vectors = %d, want one for each film", n)
	}
}

// An item whose details changed keeps the vector search read for it until
// an index run gives it a new one and publishes. A run copies the old
// vector when the document did not change, and embeds when it did.
func TestChangedItemKeepsItsVectorUntilTheNextIndex(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha", "Beta")
	if _, err := tn.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	buildIndex(t, tn, lib.ID, "fp", 1)
	if n := waitingItems(t, s); n != 0 {
		t.Fatalf("%d items keep earlier details after a first index, want none", n)
	}

	// Alpha gets an external ID, which is no part of its document, and Beta
	// a summary, which is.
	syncAll(t, tn, lib.ID, "sync-2",
		CatalogItem{RatingKey: "a", MediaType: "movie", Title: "Alpha", GUIDs: []string{"imdb://tt1"}},
		CatalogItem{RatingKey: "b", MediaType: "movie", Title: "Beta", Summary: "Changed."})
	if stale := staleItems(t, tn, lib.ID, "fp"); !slices.Equal(stale, items) {
		t.Fatalf("stale = %v, want both items", stale)
	}
	if got, want := searched(t, tn, lib.ID, "fp"), map[string]float32{"Alpha": 1, "Beta": 1}; !maps.Equal(got, want) {
		t.Errorf("searched before the next index = %v, want the old vectors %v", got, want)
	}
	if n := waitingItems(t, s); n != 2 {
		t.Errorf("%d items keep their earlier details for search, want both", n)
	}

	idx, err := tn.StartEmbeddingIndex(ctx, lib.ID, "fp", 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	batch := []ItemEmbedding{
		embeddingOf(t, tn, lib.ID, items[0], "doc-"+items[0]),
		embeddingOf(t, tn, lib.ID, items[1], "doc-changed"),
	}
	missing, err := tn.ReuseEmbeddings(ctx, idx.ID, batch)
	if err != nil || !slices.Equal(missing, []int{1}) {
		t.Fatalf("ReuseEmbeddings = %v, %v; want only Beta left to embed", missing, err)
	}
	batch[1].Vector = []float32{2}
	if err := tn.SaveEmbeddings(ctx, idx.ID, batch[1:]); err != nil {
		t.Fatal(err)
	}
	if got, want := searched(t, tn, lib.ID, "fp"), map[string]float32{"Alpha": 1, "Beta": 1}; !maps.Equal(got, want) {
		t.Errorf("searched while the index builds = %v, want the old vectors %v", got, want)
	}
	ready, err := tn.PublishEmbeddingIndex(ctx, idx.ID)
	if err != nil || ready.ItemsEmbedded != 2 {
		t.Fatalf("PublishEmbeddingIndex = %+v, %v; want both items counted", ready, err)
	}
	if got, want := searched(t, tn, lib.ID, "fp"), map[string]float32{"Alpha": 1, "Beta": 2}; !maps.Equal(got, want) {
		t.Errorf("searched after publishing = %v, want %v", got, want)
	}
	if d, v := detailsRows(t, s), vectorRows(t, s, "fp"); d != 2 || v != 2 {
		t.Errorf("%d details rows and %d vectors left, want the two in use", d, v)
	}
	if n := waitingItems(t, s); n != 0 {
		t.Errorf("%d items keep earlier details after publishing, want none", n)
	}
}

// An item that changes before it was ever embedded has no vector to keep,
// so its earlier details go at the end of the sync, index or no index.
func TestChangedItemWithoutAVectorKeepsNoEarlierDetails(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, _ := mustLibraryItems(t, tn, "conn-a", "Alpha")
	syncAll(t, tn, lib.ID, "sync-2", CatalogItem{RatingKey: "a", MediaType: "movie", Title: "Alpha", Summary: "Changed."})
	if n, d := waitingItems(t, s), detailsRows(t, s); n != 0 || d != 1 {
		t.Errorf("%d items keep earlier details and %d details rows are stored, want none kept and one row", n, d)
	}
}

// A vector made from details a sync has since replaced is not saved to the
// item's new details, which every user with that film would read.
func TestSaveEmbeddingsDropsAVectorOfReplacedDetails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, items := mustLibraryItems(t, tn, "conn-a", "Alpha")
	idx, err := tn.StartEmbeddingIndex(ctx, lib.ID, "fp", 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	read := embeddingOf(t, tn, lib.ID, items[0], "doc-old", 1)
	syncAll(t, tn, lib.ID, "sync-2", CatalogItem{RatingKey: "a", MediaType: "movie", Title: "Alpha", Summary: "Changed."})
	if err := tn.SaveEmbeddings(ctx, idx.ID, []ItemEmbedding{read}); err != nil {
		t.Fatal(err)
	}
	if stale := staleItems(t, tn, lib.ID, "fp"); !slices.Equal(stale, items) || vectorRows(t, s, "fp") != 0 {
		t.Errorf("stale = %v with %d vectors stored, want the item still to embed and nothing saved", stale, vectorRows(t, s, "fp"))
	}
}

// One user's new embed model leaves the vectors another user's ready index
// still reads; they go once no index is for their model.
func TestNewModelKeepsVectorsAnotherUsersIndexReads(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	a, b, libA, libB := twoUsersOneServer(t, s)
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha"}
	only := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Only A"}
	syncAll(t, a, libA.ID, "sync-a1", alpha, only)
	syncAll(t, b, libB.ID, "sync-b1", alpha)
	buildIndex(t, a, libA.ID, "fp-old", 1)
	buildIndex(t, b, libB.ID, "fp-old", 1)

	buildIndex(t, a, libA.ID, "fp-new", 2)
	if got, want := searched(t, b, libB.ID, "fp-old"), map[string]float32{"Alpha": 1}; !maps.Equal(got, want) {
		t.Errorf("b searches %v after a's new model, want %v", got, want)
	}
	if n := vectorRows(t, s, "fp-old"); n != 1 {
		t.Errorf("fp-old vectors = %d, want only the one b's index reads", n)
	}
	if n := buildIndex(t, b, libB.ID, "fp-new", 3); n != 0 {
		t.Errorf("b embedded %d items for the new model, want none", n)
	}
	if n := vectorRows(t, s, "fp-old"); n != 0 {
		t.Errorf("fp-old vectors = %d after every index moved on, want none", n)
	}
}

// Publishing drops the vector of a film the library no longer has, unless
// another user still has the film.
func TestPublishDropsVectorsOnlyDeletedItemsUse(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	a, b, libA, libB := twoUsersOneServer(t, s)
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha"}
	beta := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"}
	gamma := CatalogItem{RatingKey: "12", MediaType: "movie", Title: "Gamma"}
	syncAll(t, a, libA.ID, "sync-a1", alpha, beta, gamma)
	syncAll(t, b, libB.ID, "sync-b1", alpha, beta)
	buildIndex(t, a, libA.ID, "fp", 1)
	buildIndex(t, b, libB.ID, "fp", 1)

	// a no longer has Beta or Gamma; b still has Beta.
	syncAll(t, a, libA.ID, "sync-a2", alpha)
	buildIndex(t, a, libA.ID, "fp", 1)
	if got, want := searched(t, a, libA.ID, "fp"), map[string]float32{"Alpha": 1}; !maps.Equal(got, want) {
		t.Errorf("a searches %v, want %v", got, want)
	}
	if got, want := searched(t, b, libB.ID, "fp"), map[string]float32{"Alpha": 1, "Beta": 1}; !maps.Equal(got, want) {
		t.Errorf("b searches %v, want %v", got, want)
	}
	if n := vectorRows(t, s, "fp"); n != 2 {
		t.Errorf("stored vectors = %d, want Alpha's and Beta's", n)
	}
}

// The migration moves every stored embedding to its item's details row,
// and down gives every item its own copy again.
func TestMigrationMovesEmbeddingsToDetails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	a, b, libA, libB := twoUsersOneServer(t, s)
	alpha := CatalogItem{RatingKey: "10", MediaType: "movie", Title: "Alpha"}
	beta := CatalogItem{RatingKey: "11", MediaType: "movie", Title: "Beta"}
	syncAll(t, a, libA.ID, "sync-a1", alpha, beta)
	syncAll(t, b, libB.ID, "sync-b1", alpha)
	buildIndex(t, a, libA.ID, "fp", 1)
	buildIndex(t, b, libB.ID, "fp", 1)

	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 50); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM library_item_embeddings WHERE fingerprint = 'fp'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("embeddings after migrating down = %d, %v; want one for each of the three items", n, err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := searched(t, a, libA.ID, "fp"), map[string]float32{"Alpha": 1, "Beta": 1}; !maps.Equal(got, want) {
		t.Errorf("a searches %v after migrating, want %v", got, want)
	}
	if got, want := searched(t, b, libB.ID, "fp"), map[string]float32{"Alpha": 1}; !maps.Equal(got, want) {
		t.Errorf("b searches %v after migrating, want %v", got, want)
	}
	if n := vectorRows(t, s, "fp"); n != 2 {
		t.Errorf("stored vectors = %d, want one for each film", n)
	}
	if stale := append(staleItems(t, a, libA.ID, "fp"), staleItems(t, b, libB.ID, "fp")...); len(stale) != 0 {
		t.Errorf("items to embed after migrating = %v, want none", stale)
	}
}
