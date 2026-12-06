package chat

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Result sizes of search_library.
const (
	defaultSearchLimit = 10
	maxSearchLimit     = 30
)

// What search_library says when it cannot search. Each is a result, not an
// error, so the model goes on with filter_library.
const (
	noIndexNote   = "Semantic search is not ready for this library yet: its index has not finished building. filter_library still works."
	noEmbedNote   = "Semantic search is off: no embedding model is picked. filter_library still works."
	newModelNote  = "Semantic search is not ready: the index is being rebuilt for a new embedding model. filter_library still works."
	errEmptyQuery = "give a query: what to look for, in plain words"
)

// SearchInput is the input of search_library.
type SearchInput struct {
	Query string `json:"query" jsonschema_description:"What to look for, in plain words, such as a theme, mood or kind of story"`
	Limit int    `json:"limit,omitempty" jsonschema_description:"Most items to return, up to 30 (default 10)"`
}

// SearchResult is the output of search_library: item cards, one per line,
// alias first, most similar first. Note is set instead when the library
// cannot be searched.
type SearchResult struct {
	Cards string `json:"cards,omitempty"`
	Note  string `json:"note,omitempty"`
}

// SearchLibrary finds the library's items closest in meaning to a query.
func SearchLibrary() Tool {
	return Define("search_library",
		"Search the library by meaning, such as \"heist films with a twist\" or \"quiet films about grief\". "+
			"Returns item cards, one per line, starting with the item's alias, most relevant first.",
		searchLibrary)
}

// searchLibrary embeds the query with the embed role's model and ranks the
// items of the library's ready index by cosine similarity. It reads only the
// ready index, and only when the query was embedded by the model that built
// it, so a building index is never searched.
func searchLibrary(ctx context.Context, s *Session, in SearchInput) (any, error) {
	if strings.TrimSpace(in.Query) == "" {
		return nil, errors.New(errEmptyQuery)
	}
	limit, err := searchLimit(in.Limit)
	if err != nil {
		return nil, err
	}
	ready, err := s.Catalog.ReadyEmbeddingIndex(ctx, s.LibraryID)
	if errors.Is(err, store.ErrNotFound) {
		return SearchResult{Note: noIndexNote}, nil
	}
	if err != nil {
		return nil, err
	}
	if s.Embed == nil {
		return SearchResult{Note: noEmbedNote}, nil
	}
	model, err := s.Embed(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return SearchResult{Note: noEmbedNote}, nil
	}
	if err != nil {
		return nil, err
	}
	vecs, err := model.Embedder.Embed(ctx, []string{in.Query})
	if err != nil {
		return nil, err
	}
	if len(vecs) != 1 || len(vecs[0]) == 0 {
		return nil, errors.New("the embedding model returned no vector")
	}
	q := vecs[0]
	if index.Fingerprint(model.ProviderType, model.Model, len(q)) != ready.Fingerprint {
		return SearchResult{Note: newModelNote}, nil
	}
	embs, err := s.embeddings(ctx, ready)
	if err != nil {
		return nil, err
	}
	return rankCards(ctx, s, q, embs, "", limit)
}

// SimilarInput is the input of similar_items.
type SimilarInput struct {
	Item  int `json:"item" jsonschema_description:"The alias of the item to find others like"`
	Limit int `json:"limit,omitempty" jsonschema_description:"Most items to return, up to 30 (default 10)"`
}

// noVectorNote is what similar_items says about an item the ready index
// does not hold yet, such as one added since it was built.
const noVectorNote = "This item is not in the search index yet. filter_library still works."

// SimilarItems finds the library's items closest in meaning to one item.
func SimilarItems() Tool {
	return Define("similar_items",
		"Find items like one item, given its alias, such as \"more like this\". "+
			"Returns item cards, one per line, starting with the item's alias, most similar first, without the item itself.",
		similarItems)
}

// similarItems ranks the items of the library's ready index by cosine
// similarity to the item's own stored vector, so it needs no embedding call
// and works whichever embed model is picked now.
func similarItems(ctx context.Context, s *Session, in SimilarInput) (any, error) {
	limit, err := searchLimit(in.Limit)
	if err != nil {
		return nil, err
	}
	id, ok := s.Aliases.ID(in.Item)
	if !ok {
		return nil, fmt.Errorf("no item has the alias %d", in.Item)
	}
	if _, err := s.Catalog.Item(ctx, s.LibraryID, id); errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("item %d is not in this library", in.Item)
	} else if err != nil {
		return nil, err
	}
	ready, err := s.Catalog.ReadyEmbeddingIndex(ctx, s.LibraryID)
	if errors.Is(err, store.ErrNotFound) {
		return SearchResult{Note: noIndexNote}, nil
	}
	if err != nil {
		return nil, err
	}
	embs, err := s.embeddings(ctx, ready)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(embs, func(e store.ItemEmbedding) bool { return e.ItemID == id })
	if at < 0 || len(embs[at].Vector) == 0 {
		return SearchResult{Note: noVectorNote}, nil
	}
	return rankCards(ctx, s, embs[at].Vector, embs, id, limit)
}

// embeddings returns the vectors of the library's ready index, kept in
// memory when the session has Vectors. They are shared: never change them.
func (s *Session) embeddings(ctx context.Context, ready store.EmbeddingIndex) ([]store.ItemEmbedding, error) {
	if s.Vectors != nil {
		return s.Vectors.Embeddings(ctx, s.Catalog, ready)
	}
	return s.Catalog.Embeddings(ctx, s.LibraryID, ready.Fingerprint)
}

// searchLimit checks a result size, defaulting and capping it.
func searchLimit(n int) (int, error) {
	if n < 0 {
		return 0, errors.New("limit cannot be negative")
	}
	if n == 0 {
		n = defaultSearchLimit
	}
	return min(n, maxSearchLimit), nil
}

// rankCards ranks embs by cosine similarity to q, leaving out the item
// exclude, and renders the first limit live items as cards within the item
// budget, most similar first.
func rankCards(ctx context.Context, s *Session, q []float32, embs []store.ItemEmbedding, exclude string, limit int) (SearchResult, error) {
	type hit struct {
		id    string
		score float64
	}
	hits := make([]hit, 0, len(embs))
	for _, e := range embs {
		if e.ItemID != exclude && len(e.Vector) == len(q) {
			hits = append(hits, hit{e.ItemID, index.Cosine(q, e.Vector)})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int { return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.id, b.id)) })

	// Vectors kept in memory can still hold items a sync removed since the
	// index was published: skip those and take the next.
	ids := make([]string, 0, limit)
	items := make([]store.ItemDetail, 0, limit)
	for _, h := range hits {
		if len(ids) == limit {
			break
		}
		d, err := s.Catalog.Item(ctx, s.LibraryID, h.id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return SearchResult{}, err
		}
		ids = append(ids, h.id)
		items = append(items, d)
	}
	lines, err := fitLines(s, ids, func(i, alias int) string {
		return candidates.Card(alias, candidateItem(items[i].LibraryItem), s.Tier)
	})
	if err != nil {
		return SearchResult{}, err
	}
	return SearchResult{Cards: strings.Join(lines, "\n")}, nil
}
