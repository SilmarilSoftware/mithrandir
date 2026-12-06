package index

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// JobType is the job type that indexes one library. Its payload is the
// library ID.
const JobType = "index.library"

// DefaultBatchSize is how many documents one embed call sends.
const DefaultBatchSize = 32

// probeText is embedded once per run to learn the model's vector size,
// which is part of the fingerprint. Mithrandir never pulls a model: a model
// the host does not have fails the run with the host's error.
const probeText = "Mithrandir"

// Service queues index.library jobs and runs them.
type Service struct {
	Store *store.Store
	// Embedder returns the embed role's model. It returns store.ErrNotFound
	// when no embed model is picked.
	Embedder func(ctx context.Context) (ai.EmbedModel, error)
	// Wake, if set, tells the job runner a job was queued.
	Wake func()
	// AfterIndex, if set, runs when a library's first ready index is
	// published, such as queueing the auto-categorization that waits for
	// it. Its error fails the attempt.
	AfterIndex func(ctx context.Context, tn *store.Tenant, libraryID string) error
	// BatchSize is the documents sent per embed call. Zero means
	// DefaultBatchSize.
	BatchSize int
	// Clock returns now, for the time left in Status. Nil means time.Now.
	Clock func() time.Time
}

// Enabled reports whether an embed model is picked, which is when the
// semantic index exists.
func Enabled(ctx context.Context, st *store.Store) (bool, error) {
	_, _, err := st.AIRoleProvider(ctx, ai.ModelRoleEmbed)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// AfterSync queues an index of each synced, enabled library of a connection
// that just synced, when an embed model is picked. Otherwise it does nothing.
func (s *Service) AfterSync(ctx context.Context, tn *store.Tenant, connectionID string) error {
	on, err := Enabled(ctx, s.Store)
	if err != nil || !on {
		return err
	}
	libs, err := tn.Libraries(ctx)
	if err != nil {
		return err
	}
	for _, l := range libs {
		if l.ConnectionID != connectionID || l.SyncedAt.IsZero() || !l.Enabled {
			continue
		}
		// An index already running may have read the library before this
		// sync finished, so only one still waiting stands in for this one.
		_, started, err := tn.EnqueueJobUnlessQueued(ctx, JobType, []byte(l.ID))
		if err != nil {
			return fmt.Errorf("queue index: %w", err)
		}
		if started && s.Wake != nil {
			s.Wake()
		}
	}
	return nil
}

// Start queues an index of one of the user's libraries. If one is already
// queued or running, it returns that run and started is false.
func (s *Service) Start(ctx context.Context, tn *store.Tenant, libraryID string) (run store.JobRun, started bool, err error) {
	run, started, err = tn.EnqueueJobOnce(ctx, JobType, []byte(libraryID))
	if err != nil {
		return store.JobRun{}, false, fmt.Errorf("queue index: %w", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// Run is the job handler for JobType. It embeds the library's live items
// whose document or embed model changed, saving each batch as it returns,
// and then publishes the index ready in one transaction. A failed attempt
// leaves the ready index in place; the next one embeds only what is left.
// Progress counts items embedded out of items to embed.
func (s *Service) Run(ctx context.Context, j *jobs.Job) error {
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("index owner", err)
	}
	libraryID := string(j.Payload)
	lib, err := tn.Library(ctx, libraryID)
	if err != nil {
		return permanentIfNotFound("index library", err)
	}
	if !lib.Enabled {
		return nil // The library was turned off since the job was queued.
	}
	model, err := s.Embedder(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil // The embed model was unpicked since the job was queued.
	}
	if err != nil {
		return fmt.Errorf("embed model: %w", err)
	}
	probe, err := model.Embedder.Embed(ctx, []string{probeText})
	if err != nil {
		return fmt.Errorf("embed: %w", err)
	}
	if len(probe) != 1 || len(probe[0]) == 0 {
		return errors.New("embed: the model returned no vector")
	}
	fingerprint := Fingerprint(model.ProviderType, model.Model, len(probe[0]))

	// The library is read a chunk at a time, keeping only each live item's
	// hash; the items to embed are read again, a batch at a time, below.
	hashes := map[string]string{}
	err = tn.EachLibraryItemChunk(ctx, libraryID, func(chunk []store.LibraryItem) error {
		for _, it := range chunk {
			if it.DeletedAt.IsZero() {
				hashes[it.ID] = ContentHash(Document(itemOf(it)))
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	stale, err := tn.StaleEmbeddingItems(ctx, libraryID, fingerprint, hashes)
	if err != nil {
		return err
	}
	first, err := s.firstIndex(ctx, tn, j, libraryID)
	if err != nil {
		return err
	}

	total := int64(len(stale))
	idx, err := tn.StartEmbeddingIndex(ctx, libraryID, fingerprint, len(hashes), len(hashes)-len(stale))
	if err != nil {
		return err
	}
	if err := j.Progress(ctx, 0, total); err != nil {
		return err
	}
	size := s.BatchSize
	if size <= 0 {
		size = DefaultBatchSize
	}
	var done int64
	for ids := range slices.Chunk(stale, size) {
		items, err := tn.LibraryItemsByID(ctx, libraryID, ids)
		if err != nil {
			return err
		}
		// An item removed since the library was read is left out; publishing
		// drops embeddings of removed items anyway.
		items = slices.DeleteFunc(items, func(it store.LibraryItem) bool { return !it.DeletedAt.IsZero() })
		texts := make([]string, len(items))
		for i, it := range items {
			texts[i] = Document(itemOf(it))
		}
		var vecs [][]float32
		if len(texts) > 0 {
			if vecs, err = model.Embedder.Embed(ctx, texts); err != nil {
				return fmt.Errorf("embed: %w", err)
			}
		}
		if len(vecs) != len(texts) {
			return fmt.Errorf("embed: got %d vectors for %d documents", len(vecs), len(texts))
		}
		batch := make([]store.ItemEmbedding, len(items))
		for i, it := range items {
			if len(vecs[i]) != len(probe[0]) {
				return fmt.Errorf("embed: got a vector of size %d, want %d", len(vecs[i]), len(probe[0]))
			}
			batch[i] = store.ItemEmbedding{ItemID: it.ID, ContentHash: ContentHash(texts[i]), Vector: vecs[i]}
		}
		if err := tn.SaveEmbeddings(ctx, idx.ID, batch); err != nil {
			return err
		}
		done += int64(len(ids))
		if err := j.Progress(ctx, done, total); err != nil {
			return err
		}
	}
	if _, err := tn.PublishEmbeddingIndex(ctx, idx.ID); err != nil {
		return err
	}
	if first && s.AfterIndex != nil {
		if err := s.AfterIndex(ctx, tn, libraryID); err != nil {
			return fmt.Errorf("after index: %w", err)
		}
	}
	return nil
}

// firstIndex reports whether publishing now gives the library its first
// ready index, so AfterIndex must run. A ready index published since this
// job was queued counts too: only AfterIndex runs after publishing, so an
// earlier attempt that published and failed failed there, and the retry
// must call it again.
func (s *Service) firstIndex(ctx context.Context, tn *store.Tenant, j *jobs.Job, libraryID string) (bool, error) {
	ready, err := tn.ReadyEmbeddingIndex(ctx, libraryID)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	run, err := tn.JobRun(ctx, j.ID)
	if err != nil {
		return false, err
	}
	return !ready.ReadyAt.Before(run.CreatedAt), nil
}

// Hashes returns the content hash of each item's document, by item ID.
func Hashes(items []store.LibraryItem) map[string]string {
	out := make(map[string]string, len(items))
	for _, it := range items {
		out[it.ID] = ContentHash(Document(itemOf(it)))
	}
	return out
}

func itemOf(it store.LibraryItem) Item {
	return Item{
		Title: it.Title, Year: it.Year, Summary: it.Summary, Genres: it.Genres, Labels: it.Labels,
		Directors: it.Directors, Actors: it.Cast, Studio: it.Studio,
	}
}

func permanentIfNotFound(what string, err error) error {
	err = fmt.Errorf("%s: %w", what, err)
	if errors.Is(err, store.ErrNotFound) {
		return jobs.Permanent(err)
	}
	return err
}
