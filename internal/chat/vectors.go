package chat

import (
	"context"
	"sync"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// DefaultVectorIdle is how long a library's vectors stay loaded after the
// last chat search that used them.
const DefaultVectorIdle = 10 * time.Minute

// Vectors keeps the vectors of libraries' ready indexes in memory, exact
// float32, so chat does not read every one from the database for each
// search (ADR 0011). An entry is loaded on the first search, or early when
// a chat page opens; it is reloaded when another index is published, and
// dropped by Sweep once no search has used it for Idle.
//
// Entries are keyed by user and library and loaded through that user's
// tenant scope, so one user's search never sees vectors another loaded.
type Vectors struct {
	// Clock returns now. Nil means time.Now.
	Clock func() time.Time
	// Idle is how long an unused entry is kept. Zero means
	// DefaultVectorIdle.
	Idle time.Duration

	mu sync.Mutex
	m  map[vectorKey]*vectorEntry
}

type vectorKey struct{ user, library string }

// vectorEntry is one library's loaded vectors. done is closed once embs or
// err is set; until then other searches wait for the same load.
type vectorEntry struct {
	indexID string
	used    time.Time
	done    chan struct{}
	embs    []store.ItemEmbedding
	err     error
}

// Embeddings returns the vectors of ready, the library's ready index, for
// the catalog's user: the loaded ones when they are of that index, or else
// loaded now. The slice is shared: callers must not change it.
func (v *Vectors) Embeddings(ctx context.Context, cat Catalog, ready store.EmbeddingIndex) ([]store.ItemEmbedding, error) {
	e := v.entry(ctx, cat, ready)
	select {
	case <-e.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return e.embs, e.err
}

// Warm starts loading the vectors of ready in the background, if they are
// not loaded. It returns at once.
func (v *Vectors) Warm(cat Catalog, ready store.EmbeddingIndex) {
	v.entry(context.Background(), cat, ready)
}

// entry returns the entry for ready, starting its load if there is none or
// the loaded one is of another index or failed, and marks it used.
func (v *Vectors) entry(ctx context.Context, cat Catalog, ready store.EmbeddingIndex) *vectorEntry {
	k := vectorKey{cat.UserID(), ready.LibraryID}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[vectorKey]*vectorEntry{}
	}
	e := v.m[k]
	if e != nil && e.indexID == ready.ID && !failed(e) {
		e.used = v.now()
		return e
	}
	e = &vectorEntry{indexID: ready.ID, used: v.now(), done: make(chan struct{})}
	v.m[k] = e
	// The load outlives the request that started it: others wait on it.
	go func(ctx context.Context) {
		defer close(e.done)
		e.embs, e.err = cat.Embeddings(ctx, ready.LibraryID, ready.Fingerprint)
		for i := range e.embs {
			e.embs[i].ContentHash = ""
		}
	}(context.WithoutCancel(ctx))
	return e
}

// failed reports whether a finished load failed, so the next search tries
// again.
func failed(e *vectorEntry) bool {
	select {
	case <-e.done:
		return e.err != nil
	default:
		return false
	}
}

// Sweep drops the entries no search has used for Idle, so their memory can
// be freed. The app calls it every minute.
func (v *Vectors) Sweep() {
	idle := v.Idle
	if idle <= 0 {
		idle = DefaultVectorIdle
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for k, e := range v.m {
		if v.now().Sub(e.used) >= idle {
			delete(v.m, k)
		}
	}
}

// Loaded counts the libraries whose vectors are loaded or loading.
func (v *Vectors) Loaded() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.m)
}

func (v *Vectors) now() time.Time {
	if v.Clock != nil {
		return v.Clock()
	}
	return time.Now()
}
