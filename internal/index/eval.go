package index

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
)

// The embedding eval measures how well a model finds the right items for
// search queries, the way search_library uses it: documents are built with
// Document, the query is embedded as typed, and items are ranked by Cosine.
// `make eval-embeddings` runs it against the builtin model or a local Ollama
// (docs/adr/0012).

// EvalDoc is one item of the eval library.
type EvalDoc struct {
	ID   string
	Item Item
}

// EvalQuery is a search query and the IDs of the items it should find.
type EvalQuery struct {
	Query string
	Want  []string
}

// QueryResult is how one query did.
type QueryResult struct {
	Query  string
	Recall float64
	// Missed are the wanted IDs that did not rank in the top K.
	Missed []string
}

// EvalResult is how a model did over a whole eval set.
type EvalResult struct {
	// Recall is the mean recall@K over the queries.
	Recall  float64
	Queries []QueryResult
	// Docs is the number of documents embedded. IndexTime is how long
	// embedding them took; QueryTime is the mean time to embed and rank one
	// query.
	Docs                 int
	IndexTime, QueryTime time.Duration
}

// DocsPerSecond is the indexing throughput, or 0 when no time passed.
func (r EvalResult) DocsPerSecond() float64 {
	if r.IndexTime <= 0 {
		return 0
	}
	return float64(r.Docs) / r.IndexTime.Seconds()
}

// DefaultEvalK is the rank cutoff of the eval: search_library's default
// result size.
const DefaultEvalK = 10

// Eval runs an eval set against one embedding model.
type Eval struct {
	Embedder ai.Embedder
	Now      func() time.Time
	// K is the rank cutoff. Zero means DefaultEvalK.
	K int
	// BatchSize is the documents sent per embed call. Zero means
	// DefaultBatchSize.
	BatchSize int
}

// Run embeds docs, then ranks them for each query.
func (e Eval) Run(ctx context.Context, docs []EvalDoc, queries []EvalQuery) (EvalResult, error) {
	k := cmp.Or(e.K, DefaultEvalK)
	batch := cmp.Or(e.BatchSize, DefaultBatchSize)

	start := e.Now()
	vecs := make([][]float32, 0, len(docs))
	for chunk := range slices.Chunk(docs, batch) {
		texts := make([]string, len(chunk))
		for i, d := range chunk {
			texts[i] = Document(d.Item)
		}
		got, err := e.embed(ctx, texts)
		if err != nil {
			return EvalResult{}, err
		}
		vecs = append(vecs, got...)
	}
	res := EvalResult{Docs: len(docs), IndexTime: e.Now().Sub(start)}

	var spent time.Duration
	for _, q := range queries {
		start := e.Now()
		got, err := e.embed(ctx, []string{q.Query})
		if err != nil {
			return EvalResult{}, err
		}
		ranked := Rank(got[0], docs, vecs)
		spent += e.Now().Sub(start)

		qr := QueryResult{Query: q.Query, Recall: Recall(ranked, q.Want, k)}
		top := ranked[:min(k, len(ranked))]
		for _, id := range q.Want {
			if !slices.Contains(top, id) {
				qr.Missed = append(qr.Missed, id)
			}
		}
		res.Queries = append(res.Queries, qr)
		res.Recall += qr.Recall
	}
	if n := len(queries); n > 0 {
		res.Recall /= float64(n)
		res.QueryTime = spent / time.Duration(n)
	}
	return res, nil
}

func (e Eval) embed(ctx context.Context, texts []string) ([][]float32, error) {
	vecs, err := e.Embedder.Embed(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("embed: %w", err)
	}
	if len(vecs) != len(texts) {
		return nil, fmt.Errorf("embed: got %d vectors for %d texts", len(vecs), len(texts))
	}
	for _, v := range vecs {
		if len(v) == 0 {
			return nil, errors.New("embed: the model returned an empty vector")
		}
	}
	return vecs, nil
}

// Rank orders docs by the cosine similarity of their vectors to q, best
// first, ties by ID, as search_library does. vecs[i] is docs[i]'s vector.
func Rank(q []float32, docs []EvalDoc, vecs [][]float32) []string {
	type hit struct {
		id    string
		score float64
	}
	hits := make([]hit, len(docs))
	for i, d := range docs {
		hits[i] = hit{d.ID, Cosine(q, vecs[i])}
	}
	slices.SortFunc(hits, func(a, b hit) int { return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.id, b.id)) })
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.id
	}
	return ids
}

// Recall is the share of want found in the first k of ranked. A query that
// wants nothing scores 1.
func Recall(ranked, want []string, k int) float64 {
	if len(want) == 0 {
		return 1
	}
	top := ranked[:min(k, len(ranked))]
	found := 0
	for _, id := range want {
		if slices.Contains(top, id) {
			found++
		}
	}
	return float64(found) / float64(len(want))
}

// Cosine is the cosine similarity of two vectors of one length, or 0 when
// either is all zeros.
func Cosine(a, b []float32) float64 {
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
