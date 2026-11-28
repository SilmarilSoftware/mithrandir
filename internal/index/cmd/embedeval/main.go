// Command embedeval runs the embedding eval set against embedding models and
// prints recall@10, indexing speed and query time for each. A candidate is
// either `builtin`, the in-process model (docs/adr/0015), or the name of a
// model already pulled on a local Ollama. `make eval-embeddings` runs it; it
// is a manual step, never part of CI (docs/adr/0012).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
)

// builtinCandidate names the builtin model in -models.
const builtinCandidate = "builtin"

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "embedeval:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("embedeval", flag.ContinueOnError)
	setPath := flags.String("set", "testdata/evals/embeddings/queries.json", "eval set")
	models := flags.String("models", builtinCandidate, "comma-separated candidates: builtin, or embedding models already pulled on Ollama")
	builtinDir := flags.String("builtin-dir", "models/granite-embedding-small-english-r2", "the builtin model's files (make model)")
	ollamaURL := flags.String("ollama", "http://localhost:11434", "Ollama base URL, used only for Ollama candidates")
	verbose := flags.Bool("v", false, "list the queries each model missed")
	if err := flags.Parse(args); err != nil {
		return err
	}
	docs, queries, err := load(*setPath)
	if err != nil {
		return err
	}
	embedders := &embedders{builtinDir: *builtinDir, ollamaURL: *ollamaURL}
	defer embedders.close()

	_, _ = fmt.Fprintf(out, "%d queries over %d movies, recall@%d\n\n", len(queries), len(docs), index.DefaultEvalK)
	_, _ = fmt.Fprintln(out, "| Model | Recall@10 | Docs/s | Index time | Mean query time |")
	_, _ = fmt.Fprintln(out, "| --- | --- | --- | --- | --- |")
	var misses strings.Builder
	for _, model := range strings.Split(*models, ",") {
		model = strings.TrimSpace(model)
		emb, label, err := embedders.get(ctx, model)
		if err != nil {
			return fmt.Errorf("%s: %w", model, err)
		}
		eval := index.Eval{Embedder: emb, Now: time.Now}
		res, err := eval.Run(ctx, docs, queries)
		if err != nil {
			return fmt.Errorf("%s: %w", model, err)
		}
		_, _ = fmt.Fprintf(out, "| %s | %.3f | %.1f | %s | %s |\n", label, res.Recall, res.DocsPerSecond(),
			res.IndexTime.Round(time.Millisecond), res.QueryTime.Round(time.Millisecond))
		for _, q := range res.Queries {
			if len(q.Missed) > 0 {
				fmt.Fprintf(&misses, "%s missed for %q: %s\n", label, q.Query, strings.Join(q.Missed, ", "))
			}
		}
	}
	if *verbose && misses.Len() > 0 {
		_, _ = fmt.Fprintf(out, "\n%s", misses.String())
	}
	return nil
}

// embedders opens each kind of candidate once, on first use, so a run of
// only the builtin model never needs Ollama and one without it never loads
// the builtin model.
type embedders struct {
	builtinDir, ollamaURL string
	builtin               *ai.BuiltinEmbedder
	ollama                *ai.OllamaProvider
}

// get returns the embedder for a candidate and the label it prints under.
func (e *embedders) get(ctx context.Context, model string) (ai.Embedder, string, error) {
	if model == builtinCandidate {
		if e.builtin == nil {
			b, err := ai.NewBuiltinEmbedder(ctx, e.builtinDir)
			if err != nil {
				return nil, "", err
			}
			e.builtin = b
		}
		return e.builtin, builtinCandidate + " (" + ai.BuiltinEmbedModel + ")", nil
	}
	if e.ollama == nil {
		o, err := ai.NewOllama(ctx, ai.OllamaConfig{BaseURL: e.ollamaURL})
		if err != nil {
			return nil, "", err
		}
		e.ollama = o
	}
	return e.ollama.Embedder(model), model, nil
}

func (e *embedders) close() {
	if e.builtin != nil {
		_ = e.builtin.Close()
	}
}

// set is the eval set file: queries naming the movies they want by title,
// and the fakeplex fixture they search, relative to the set file.
type set struct {
	Library string `json:"library"`
	Queries []struct {
		Query string   `json:"query"`
		Want  []string `json:"want"`
	} `json:"queries"`
}

// load reads an eval set and its library. Wanted titles become movie
// titles as IDs, so a miss reads as a title.
func load(path string) ([]index.EvalDoc, []index.EvalQuery, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a path the person running the eval chose
	if err != nil {
		return nil, nil, err
	}
	var s set
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	fx, err := fakeplex.LoadFile(filepath.Join(filepath.Dir(path), s.Library))
	if err != nil {
		return nil, nil, err
	}

	var docs []index.EvalDoc
	titles := map[string]bool{}
	for _, sec := range fx.Sections {
		for _, m := range sec.Movies {
			if titles[m.Title] {
				return nil, nil, fmt.Errorf("library: two movies are titled %q", m.Title)
			}
			titles[m.Title] = true
			it := index.Item{Title: m.Title, Year: m.Year, Summary: m.Summary, Genres: m.Genres,
				Labels: m.Labels, Actors: m.Cast, Studio: m.Studio}
			if m.Director != "" {
				it.Directors = []string{m.Director}
			}
			docs = append(docs, index.EvalDoc{ID: m.Title, Item: it})
		}
	}

	var errs []error
	queries := make([]index.EvalQuery, 0, len(s.Queries))
	for _, q := range s.Queries {
		if q.Query == "" || len(q.Want) == 0 || len(q.Want) > index.DefaultEvalK {
			errs = append(errs, fmt.Errorf("query %q must have text and 1 to %d wanted movies", q.Query, index.DefaultEvalK))
		}
		for _, w := range q.Want {
			if !titles[w] {
				errs = append(errs, fmt.Errorf("query %q wants %q, which is not in the library", q.Query, w))
			}
		}
		queries = append(queries, index.EvalQuery{Query: q.Query, Want: q.Want})
	}
	if len(queries) == 0 {
		errs = append(errs, errors.New("the eval set has no queries"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return docs, queries, nil
}
