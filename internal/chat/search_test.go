package chat

import (
	"context"
	"encoding/json"
	"errors"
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
		batch[i] = store.ItemEmbedding{ItemID: it.ID, ContentHash: index.ContentHash(docs[i]), Vector: vecs[i]}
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
