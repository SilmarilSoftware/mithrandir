package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// embedModel returns a fakellm embed model, as the embed role would.
func embedModel(model string) func(context.Context) (ai.EmbedModel, error) {
	return func(ctx context.Context) (ai.EmbedModel, error) {
		p, err := ai.NewOpenAICompatible(ctx, ai.OpenAICompatibleConfig{Name: "fake", BaseURL: shared.llm.URL + "/v1"})
		if err != nil {
			return ai.EmbedModel{}, err
		}
		return ai.EmbedModel{Embedder: p.Embedder(model), ProviderType: ai.TypeOpenAICompatible, Model: model}, nil
	}
}

// document is the search document of a library item.
func document(it store.LibraryItem) string {
	return index.Document(index.Item{Title: it.Title, Year: it.Year, Summary: it.Summary, Genres: it.Genres, Labels: it.Labels,
		Directors: it.Directors, Actors: it.Cast, Studio: it.Studio})
}

// buildIndex embeds every item of the library with fake-embed and, if
// publish is set, makes it the ready index.
func buildIndex(tl tenantLibrary, publish bool) error {
	ctx := context.Background()
	m, err := embedModel("fake-embed")(ctx)
	if err != nil {
		return err
	}
	items, err := tl.tn.LibraryItems(ctx, tl.lib.ID)
	if err != nil {
		return err
	}
	docs := make([]string, len(items))
	for i, it := range items {
		docs[i] = document(it)
	}
	vecs, err := m.Embedder.Embed(ctx, docs)
	if err != nil {
		return err
	}
	if len(vecs) == 0 {
		return errors.New("no vectors")
	}
	idx, err := tl.tn.StartEmbeddingIndex(ctx, tl.lib.ID, index.Fingerprint(m.ProviderType, m.Model, len(vecs[0])), len(items), 0)
	if err != nil {
		return err
	}
	batch := make([]store.ItemEmbedding, len(items))
	for i, it := range items {
		batch[i] = store.ItemEmbedding{ItemID: it.ID, DetailsID: it.DetailsID, ContentHash: index.ContentHash(docs[i]), Vector: vecs[i]}
	}
	if err := tl.tn.SaveEmbeddings(ctx, idx.ID, batch); err != nil {
		return err
	}
	if publish {
		_, err = tl.tn.PublishEmbeddingIndex(ctx, idx.ID)
	}
	return err
}

func indexFixture(tl tenantLibrary) error { return buildIndex(tl, true) }

func TestSearchLibrary(t *testing.T) {
	a, _, _ := fixture(t)
	items, err := a.tn.LibraryItems(context.Background(), a.lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	// fakellm's vectors carry no meaning, but a query equal to an item's
	// document is that item's vector, so the item must rank first.
	target := items[7]
	input, err := json.Marshal(SearchInput{Query: document(target), Limit: 3})
	if err != nil {
		t.Fatal(err)
	}

	s := NewSession(a.tn, a.lib.ID, 200_000, nil)
	s.Embed = embedModel("fake-embed")
	got, errMsg := call[SearchResult](t, SearchLibrary(), s, string(input))
	if errMsg != "" || got.Note != "" {
		t.Fatalf("search = %+v, %q", got, errMsg)
	}
	titles := cardTitles(t, s, a, got.Cards)
	if len(titles) != 3 || titles[0] != target.Title {
		t.Errorf("titles = %v, want 3 starting with %q", titles, target.Title)
	}

	got, _ = call[SearchResult](t, SearchLibrary(), s, `{"query":"anything","limit":500}`)
	if n := len(strings.Split(got.Cards, "\n")); n != maxSearchLimit {
		t.Errorf("a limit over the cap gave %d cards, want %d", n, maxSearchLimit)
	}

	s.ItemTokens = 60 // a few basic cards
	got, _ = call[SearchResult](t, SearchLibrary(), s, `{"query":"anything"}`)
	if n := len(strings.Split(got.Cards, "\n")); n < 1 || n >= defaultSearchLimit {
		t.Errorf("with a small item budget got %d cards, want the few that fit", n)
	}

	for _, tt := range []struct{ name, input, wantErr string }{
		{"empty query", `{"query":"  "}`, "give a query"},
		{"negative limit", `{"query":"x","limit":-1}`, "negative"},
	} {
		if _, errMsg := call[SearchResult](t, SearchLibrary(), s, tt.input); !strings.Contains(errMsg, tt.wantErr) {
			t.Errorf("%s: error = %q, want %q", tt.name, errMsg, tt.wantErr)
		}
	}
}

func TestSearchLibraryNeedsAReadyIndex(t *testing.T) {
	a, b, _ := fixture(t)
	search := func(s *Session) SearchResult {
		t.Helper()
		got, errMsg := call[SearchResult](t, SearchLibrary(), s, `{"query":"space westerns"}`)
		if errMsg != "" {
			t.Fatal(errMsg)
		}
		if got.Cards != "" || !strings.Contains(got.Note, "filter_library still works") {
			t.Errorf("result = %+v, want a note and no cards", got)
		}
		return got
	}
	session := func(tl tenantLibrary, libraryID string, embed func(context.Context) (ai.EmbedModel, error)) *Session {
		s := NewSession(tl.tn, libraryID, 8192, nil)
		s.Embed = embed
		return s
	}

	if got := search(session(b, b.lib.ID, embedModel("fake-embed"))); got.Note != noIndexNote {
		t.Errorf("no index: note = %q", got.Note)
	}
	// A building index is never searched.
	if err := buildIndex(b, false); err != nil {
		t.Fatal(err)
	}
	if got := search(session(b, b.lib.ID, embedModel("fake-embed"))); got.Note != noIndexNote {
		t.Errorf("building index: note = %q", got.Note)
	}
	// Nor is another user's ready index.
	if got := search(session(b, a.lib.ID, embedModel("fake-embed"))); got.Note != noIndexNote {
		t.Errorf("another user's library: note = %q", got.Note)
	}
	// A query embedded by another model than the index's cannot be compared.
	if got := search(session(a, a.lib.ID, embedModel("other-embed"))); got.Note != newModelNote {
		t.Errorf("new embed model: note = %q", got.Note)
	}
	unpicked := func(context.Context) (ai.EmbedModel, error) { return ai.EmbedModel{}, store.ErrNotFound }
	for _, embed := range []func(context.Context) (ai.EmbedModel, error){nil, unpicked} {
		if got := search(session(a, a.lib.ID, embed)); got.Note != noEmbedNote {
			t.Errorf("no embed model: note = %q", got.Note)
		}
	}
}

func TestSimilarItems(t *testing.T) {
	ctx := context.Background()
	a, _, _ := fixture(t)
	items, err := a.tn.LibraryItems(ctx, a.lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	seed := items[4]
	// The expected order: every other item by cosine similarity to the
	// seed's own stored vector.
	ready, err := a.tn.ReadyEmbeddingIndex(ctx, a.lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	embs, err := a.tn.Embeddings(ctx, a.lib.ID, ready.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	vectors := map[string][]float32{}
	for _, e := range embs {
		vectors[e.ItemID] = e.Vector
	}
	var others []store.LibraryItem
	for _, it := range items {
		if it.ID != seed.ID {
			others = append(others, it)
		}
	}
	slices.SortStableFunc(others, func(x, y store.LibraryItem) int {
		return cmp.Or(cmp.Compare(index.Cosine(vectors[seed.ID], vectors[y.ID]), index.Cosine(vectors[seed.ID], vectors[x.ID])), cmp.Compare(x.ID, y.ID))
	})
	var want []string
	for _, it := range others[:4] {
		want = append(want, it.Title)
	}

	// No embed model is needed: the seed's vector is already stored.
	s := NewSession(a.tn, a.lib.ID, 200_000, nil)
	alias := s.Aliases.Alias(seed.ID)
	got, errMsg := call[SearchResult](t, SimilarItems(), s, fmt.Sprintf(`{"item":%d,"limit":4}`, alias))
	if errMsg != "" || got.Note != "" {
		t.Fatalf("similar = %+v, %q", got, errMsg)
	}
	if titles := cardTitles(t, s, a, got.Cards); !slices.Equal(titles, want) {
		t.Errorf("titles = %v, want %v", titles, want)
	}

	got, _ = call[SearchResult](t, SimilarItems(), s, fmt.Sprintf(`{"item":%d,"limit":500}`, alias))
	if n := len(strings.Split(got.Cards, "\n")); n != min(maxSearchLimit, len(items)-1) {
		t.Errorf("a limit over the cap gave %d cards, want %d", n, min(maxSearchLimit, len(items)-1))
	}
	if strings.Contains(got.Cards, seed.Title+" (") {
		t.Errorf("the seed %q is among its own similar items:\n%s", seed.Title, got.Cards)
	}

	for _, tt := range []struct{ name, input, wantErr string }{
		{"unknown alias", `{"item":999}`, "no item has the alias 999"},
		{"negative limit", fmt.Sprintf(`{"item":%d,"limit":-1}`, alias), "negative"},
	} {
		if _, errMsg := call[SearchResult](t, SimilarItems(), s, tt.input); !strings.Contains(errMsg, tt.wantErr) {
			t.Errorf("%s: error = %q, want %q", tt.name, errMsg, tt.wantErr)
		}
	}
}

func TestSimilarItemsNeedsAReadyIndexAndTheUsersItem(t *testing.T) {
	ctx := context.Background()
	a, b, _ := fixture(t)
	itemsB, err := b.tn.LibraryItems(ctx, b.lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	itemsA, err := a.tn.LibraryItems(ctx, a.lib.ID)
	if err != nil {
		t.Fatal(err)
	}

	// b's library has no ready index.
	s := NewSession(b.tn, b.lib.ID, 8192, nil)
	got, errMsg := call[SearchResult](t, SimilarItems(), s, fmt.Sprintf(`{"item":%d}`, s.Aliases.Alias(itemsB[0].ID)))
	if errMsg != "" || got.Cards != "" || got.Note != noIndexNote {
		t.Errorf("no index: result = %+v, %q, want the note", got, errMsg)
	}
	// An alias for another user's item is not in this library.
	_, errMsg = call[SearchResult](t, SimilarItems(), s, fmt.Sprintf(`{"item":%d}`, s.Aliases.Alias(itemsA[0].ID)))
	if !strings.Contains(errMsg, "not in this library") {
		t.Errorf("another user's item: error = %q", errMsg)
	}
}
