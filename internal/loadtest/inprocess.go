package loadtest

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"runtime"
	"slices"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Component is one in-process step, timed on the database the run left.
type Component struct {
	Name    string
	Took    time.Duration
	AllocMB float64
	Detail  string
}

// measure times fn and counts what it allocated.
func measure(name string, fn func() (string, error)) (Component, error) {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	detail, err := fn()
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	return Component{Name: name, Took: took, AllocMB: float64(after.TotalAlloc-before.TotalAlloc) / (1 << 20), Detail: detail}, err
}

// components times what categorize and chat do with the whole library:
// read it, build the candidate engine's input, discover groups, and load
// and rank every vector for one search. It also times the categorize
// summary job and the status a page polls, which reads that summary, with a
// price so the status estimates the next run.
func (r *runner) components(ctx context.Context) error {
	st, err := store.Open(ctx, r.app.dbPath, store.Options{})
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	tn, err := st.Tenant(ctx, r.userID)
	if err != nil {
		return err
	}
	vectors := &chat.Vectors{}
	categorizer := &categorize.Service{Store: st, Quote: func(context.Context) (ai.RoleQuote, error) {
		return ai.RoleQuote{Price: &ai.Price{Input: 1, Output: 5}}, nil
	}}
	var (
		in   candidates.Library
		embs []store.ItemEmbedding
	)
	steps := []struct {
		name string
		fn   func() (string, error)
	}{
		{"read library (LibraryItems)", func() (string, error) {
			items, err := tn.LibraryItems(ctx, r.libraryID)
			return fmt.Sprintf("%d items", len(items)), err
		}},
		{"candidate input (categorize.LibraryInput)", func() (string, error) {
			in, err = categorize.LibraryInput(ctx, tn, r.libraryID)
			return fmt.Sprintf("%d items, %d collections", len(in.Items), len(in.Collections)), err
		}},
		{"discover groups (candidates.Discover)", func() (string, error) {
			groups := candidates.Discover(in)
			return fmt.Sprintf("%d groups", len(groups)), nil
		}},
		{"categorize summary job (Summarize)", func() (string, error) {
			return "", categorizer.Summarize(ctx, &jobs.Job{Type: categorize.SummaryJobType, UserID: r.userID, Payload: []byte(r.libraryID)})
		}},
		{"categorize status (Status)", func() (string, error) {
			s, err := categorizer.Status(ctx, tn, r.libraryID)
			if err == nil && (s.Stale || s.Next == nil) {
				err = errors.New("want a fresh status with an estimate")
			}
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%d groups left, estimate of %d", s.Remaining, s.Next.Groups), nil
		}},
		{"load vectors (Tenant.Embeddings)", func() (string, error) {
			ready, err := tn.ReadyEmbeddingIndex(ctx, r.libraryID)
			if err != nil {
				return "", err
			}
			embs, err = tn.Embeddings(ctx, r.libraryID, ready.Fingerprint)
			return fmt.Sprintf("%d vectors", len(embs)), err
		}},
		{"rank vectors (cosine, top 30)", func() (string, error) {
			return rank(embs)
		}},
		{"load vectors into chat's cache (chat.Vectors)", func() (string, error) {
			ready, err := tn.ReadyEmbeddingIndex(ctx, r.libraryID)
			if err != nil {
				return "", err
			}
			embs, err := vectors.Embeddings(ctx, tn, ready)
			return fmt.Sprintf("%d vectors", len(embs)), err
		}},
		{"warm chat search (cached vectors, rank)", func() (string, error) {
			ready, err := tn.ReadyEmbeddingIndex(ctx, r.libraryID)
			if err != nil {
				return "", err
			}
			embs, err := vectors.Embeddings(ctx, tn, ready)
			if err != nil {
				return "", err
			}
			return rank(embs)
		}},
	}
	for _, s := range steps {
		c, err := measure(s.name, s.fn)
		if err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		r.rep.Components = append(r.rep.Components, c)
	}
	return nil
}

// rank orders embs by cosine similarity to the middle one, as a search
// ranks them.
func rank(embs []store.ItemEmbedding) (string, error) {
	if len(embs) == 0 {
		return "", errors.New("no vectors")
	}
	q := embs[len(embs)/2].Vector
	type hit struct {
		id    string
		score float64
	}
	hits := make([]hit, 0, len(embs))
	for _, e := range embs {
		hits = append(hits, hit{e.ItemID, index.Cosine(q, e.Vector)})
	}
	slices.SortFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	return fmt.Sprintf("best %.3f", hits[0].score), nil
}

// TVProjection is what syncing every episode as an item would cost: the
// fake Plex's episode listing read page by page over HTTP, and each page
// saved with the movie sync's store call, as a TV sync built the same way
// would.
type TVProjection struct {
	Shows, Episodes int
	Took            time.Duration
	// FetchTook is the part spent reading and decoding Plex's pages.
	FetchTook  time.Duration
	PerSecond  float64
	DBGrowthMB float64
	// DocTokens is the average length of an episode's search document, in
	// estimated tokens, which drives the embedding cost.
	DocTokens int
}

// projectTV syncs the show section's episodes into a new library of the
// same user, with the same store calls the movie sync makes.
func (r *runner) projectTV(ctx context.Context, plexURL string) (*TVProjection, error) {
	st, err := store.Open(ctx, r.app.dbPath, store.Options{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	tn, err := st.Tenant(ctx, r.userID)
	if err != nil {
		return nil, err
	}
	lib, err := tn.SaveLibrary(ctx, r.connectionID, "2", "TV Shows", "show", true)
	if err != nil {
		return nil, err
	}
	before := fileMB(r.app.dbPath) + fileMB(r.app.dbPath+"-wal")
	out := &TVProjection{Shows: r.o.Shows}
	const syncID = "load-tv-sync"
	var tokens int
	start := time.Now()
	for offset := 0; ; {
		t0 := time.Now()
		page, total, err := episodePage(ctx, plexURL, offset, 100)
		out.FetchTook += time.Since(t0)
		if err != nil {
			return nil, err
		}
		for _, it := range page {
			tokens += candidates.EstimateTokens(index.Document(index.Item{Title: it.Title, Year: it.Year, Summary: it.Summary, Directors: it.Directors}))
		}
		if _, err := tn.SaveLibraryItems(ctx, lib.ID, syncID, page); err != nil {
			return nil, err
		}
		offset += len(page)
		out.Episodes = offset
		if len(page) == 0 || offset >= total {
			break
		}
	}
	if _, err := tn.FinishLibrarySync(ctx, lib.ID, syncID, time.Time{}, nil); err != nil {
		return nil, err
	}
	out.Took = time.Since(start)
	out.PerSecond = float64(out.Episodes) / out.Took.Seconds()
	out.DBGrowthMB = fileMB(r.app.dbPath) + fileMB(r.app.dbPath+"-wal") - before
	if out.Episodes > 0 {
		out.DocTokens = tokens / out.Episodes
	}
	return out, nil
}

// episodePage reads one page of the show section's episodes, as Plex lists
// them with type=4, and maps each to a catalog item titled with its show,
// season and number.
func episodePage(ctx context.Context, plexURL string, offset, size int) ([]store.CatalogItem, int, error) {
	u := fmt.Sprintf("%s/library/sections/2/all?type=4&includeGuids=1&X-Plex-Container-Start=%d&X-Plex-Container-Size=%d", plexURL, offset, size)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("X-Plex-Token", "fake-server-token")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("episodes: status %d", resp.StatusCode)
	}
	type tag struct{ Tag string }
	var body struct {
		MediaContainer struct {
			TotalSize int
			Metadata  []struct {
				RatingKey, GUID, Title, Summary, Thumb, GrandparentTitle string
				Year, Index, ParentIndex, Duration                       int
				Director, Writer                                         []tag
				GUIDs                                                    []struct{ ID string } `json:"Guid"`
			}
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, 0, err
	}
	items := make([]store.CatalogItem, 0, len(body.MediaContainer.Metadata))
	for _, m := range body.MediaContainer.Metadata {
		it := store.CatalogItem{
			RatingKey: m.RatingKey, MediaType: "episode", PlexGUID: m.GUID,
			Title: fmt.Sprintf("%s S%02dE%02d %s", m.GrandparentTitle, m.ParentIndex, m.Index, m.Title),
			Year:  m.Year, Summary: m.Summary, Thumb: m.Thumb, Duration: time.Duration(m.Duration) * time.Millisecond,
		}
		for _, d := range m.Director {
			it.Directors = append(it.Directors, d.Tag)
		}
		for _, g := range m.GUIDs {
			it.GUIDs = append(it.GUIDs, g.ID)
		}
		items = append(items, it)
	}
	return items, body.MediaContainer.TotalSize, nil
}

// BuiltinSpeed is the builtin model's measured speed, and how long it
// would take to embed the run's library at that speed.
type BuiltinSpeed struct {
	Docs              int
	Took              time.Duration
	DocsPerSecond     float64
	ProjectedMovies   time.Duration
	ProjectedEpisodes time.Duration `json:",omitempty"`
}

// builtinSpeed embeds the first n documents of the library in batches, as
// the index job does, with the builtin model loaded in this process.
func builtinSpeed(ctx context.Context, dir, dbPath, userID, libraryID string, n int) (*BuiltinSpeed, error) {
	st, err := store.Open(ctx, dbPath, store.Options{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	tn, err := st.Tenant(ctx, userID)
	if err != nil {
		return nil, err
	}
	items, err := tn.LibraryItems(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	docs := make([]string, 0, min(n, len(items)))
	for _, it := range items[:min(n, len(items))] {
		docs = append(docs, index.Document(index.Item{
			Title: it.Title, Year: it.Year, Summary: it.Summary, Genres: it.Genres, Labels: it.Labels,
			Directors: it.Directors, Actors: it.Cast, Studio: it.Studio,
		}))
	}
	emb, err := ai.NewBuiltinEmbedder(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = emb.Close() }()
	start := time.Now()
	for batch := range slices.Chunk(docs, index.DefaultBatchSize) {
		if _, err := emb.Embed(ctx, batch); err != nil {
			return nil, err
		}
	}
	took := time.Since(start)
	rate := float64(len(docs)) / took.Seconds()
	return &BuiltinSpeed{Docs: len(docs), Took: took, DocsPerSecond: rate}, nil
}

// TableCount is a table's rows and, where SQLite's dbstat is built in, its
// size on disk with its indexes.
type TableCount struct {
	Name   string
	Rows   int64
	SizeMB float64 `json:",omitempty"`
}

// countTables counts the rows of every table with at least one row.
func countTables(ctx context.Context, dbPath string) ([]TableCount, error) {
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	names, err := tableNames(ctx, db)
	if err != nil {
		return nil, err
	}
	sizes := tableSizes(ctx, db)
	var out []TableCount
	for _, n := range names {
		var c int64
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM "`+n+`"`).Scan(&c); err != nil {
			return nil, err
		}
		if c > 0 {
			out = append(out, TableCount{Name: n, Rows: c, SizeMB: sizes[n]})
		}
	}
	slices.SortFunc(out, func(a, b TableCount) int { return cmp.Or(cmp.Compare(b.SizeMB, a.SizeMB), cmp.Compare(b.Rows, a.Rows)) })
	return out, nil
}

// tablesAdded is what each table gained between two counts: rows and
// megabytes, largest first, leaving out the tables that did not change.
func tablesAdded(before, after []TableCount) []TableCount {
	was := map[string]TableCount{}
	for _, t := range before {
		was[t.Name] = t
	}
	var out []TableCount
	for _, t := range after {
		d := TableCount{Name: t.Name, Rows: t.Rows - was[t.Name].Rows, SizeMB: t.SizeMB - was[t.Name].SizeMB}
		if d.Rows != 0 || math.Abs(d.SizeMB) >= 0.05 {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b TableCount) int { return cmp.Or(cmp.Compare(b.SizeMB, a.SizeMB), cmp.Compare(b.Rows, a.Rows)) })
	return out
}

func tableNames(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// tableSizes is each table's size with its indexes, in megabytes, from
// SQLite's dbstat table, or nothing where the driver lacks it.
func tableSizes(ctx context.Context, db *sql.DB) map[string]float64 {
	sizes := map[string]float64{}
	rows, err := db.QueryContext(ctx, `SELECT coalesce(m.tbl_name, d.name), sum(d.pgsize) FROM dbstat d LEFT JOIN sqlite_master m ON m.name = d.name GROUP BY 1`)
	if err != nil {
		return sizes
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n string
		var b int64
		if rows.Scan(&n, &b) == nil {
			sizes[n] = float64(b) / (1 << 20)
		}
	}
	return sizes
}
