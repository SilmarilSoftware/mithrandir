package chat

import (
	"cmp"
	"context"
	"errors"
	"math"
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
	switch {
	case strings.TrimSpace(in.Query) == "":
		return nil, errors.New(errEmptyQuery)
	case in.Limit < 0:
		return nil, errors.New("limit cannot be negative")
	}
	limit := in.Limit
	if limit == 0 {
		limit = defaultSearchLimit
	}
	limit = min(limit, maxSearchLimit)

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
	embs, err := s.Catalog.Embeddings(ctx, s.LibraryID, ready.Fingerprint)
	if err != nil {
		return nil, err
	}

	type hit struct {
		id    string
		score float64
	}
	hits := make([]hit, 0, len(embs))
	for _, e := range embs {
		if len(e.Vector) == len(q) {
			hits = append(hits, hit{e.ItemID, cosine(q, e.Vector)})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int { return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.id, b.id)) })
	hits = hits[:min(limit, len(hits))]

	ids := make([]string, 0, len(hits))
	items := make([]store.ItemDetail, 0, len(hits))
	for _, h := range hits {
		d, err := s.Catalog.Item(ctx, s.LibraryID, h.id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ids = append(ids, h.id)
		items = append(items, d)
	}
	lines, err := fitLines(s, ids, func(i, alias int) string {
		return candidates.Card(alias, candidateItem(items[i].LibraryItem), s.Tier)
	})
	if err != nil {
		return nil, err
	}
	return SearchResult{Cards: strings.Join(lines, "\n")}, nil
}

// cosine is the cosine similarity of two vectors of one length, or 0 when
// either is all zeros.
func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}
