// Package categorize is auto-categorization: the proposals.categorize job.
// It runs the candidate engine over a library, asks the categorize model to
// judge one group per call, saves each validated answer as it arrives, and
// stages every kept group as one auto proposal run at the end. Nothing is
// written to Plex. See docs/architecture.md, AI.
package categorize

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/errcode"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// JobType is the job type of a categorization. Its payload is the library ID.
const JobType = "proposals.categorize"

// DefaultBatchSize is how many groups a run judges, at most, until an admin
// picks another number in Settings › Libraries. A large library is judged a
// batch at a time, strongest groups first, so a run stays short on a local
// model and the review queue stays small.
const DefaultBatchSize = store.DefaultCategorizeBatchSize

var (
	// ErrServerOwnerRequired means Plex does not report the user as the
	// server owner. Categorization proposes collections, which only the
	// owner manages.
	ErrServerOwnerRequired = errcode.New(errcode.ServerOwnerRequired, "only the server owner can auto-categorize its libraries")
	// ErrNoModel means no model is picked for the categorize role.
	ErrNoModel = errors.New("no model is picked for categorization; pick one in the model settings")
	// ErrLibraryDisabled means the library is turned off, so Mithrandir
	// does not organise it.
	ErrLibraryDisabled = errcode.New(errcode.LibraryDisabled, "this library is turned off; an admin can turn it on in the library settings")
)

// Service starts categorizations and runs them as jobs.
type Service struct {
	Store *store.Store
	// Model returns the categorize role's model. It returns store.ErrNotFound
	// when no model is picked.
	Model func(ctx context.Context) (ai.Model, error)
	// Quote, if set, returns the categorize model's window and price, for
	// the estimate of the next run.
	Quote func(ctx context.Context) (ai.RoleQuote, error)
	// Wake, if set, tells the job runner a job was queued.
	Wake func()
	// BatchSize, if above zero, is how many groups a run judges, at most,
	// in place of the instance setting (store.CategorizeBatchSize).
	BatchSize int

	estimates estimateCache
	recounts  recountQueue
}

// estimateKey names an estimate of the next run: it changes when the
// summary is counted again, a run judges more groups, or the model's window
// changes.
type estimateKey struct {
	user, library string
	computed      time.Time
	judged        int64
	groups        int
	window        int
}

// estimateCache keeps the last estimates Status made, since a page polls
// it and building one reads every item of the next batch.
type estimateCache struct {
	mu sync.Mutex
	m  map[estimateKey]Estimate
}

// maxEstimates bounds estimateCache; a key per library is what it holds in
// practice.
const maxEstimates = 64

func (c *estimateCache) get(k estimateKey) (Estimate, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	return e, ok
}

func (c *estimateCache) put(k estimateKey, e Estimate) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= maxEstimates {
		c.m = map[estimateKey]Estimate{}
	}
	c.m[k] = e
}

// Start queues a categorization of one of the user's libraries. If one is
// already queued or running, it returns that run and started is false. A
// foreign library is store.ErrNotFound.
func (s *Service) Start(ctx context.Context, tn *store.Tenant, libraryID string) (run store.JobRun, started bool, err error) {
	lib, err := tn.Library(ctx, libraryID)
	if err != nil {
		return store.JobRun{}, false, err
	}
	if err := s.readyLibrary(ctx, tn, lib); err != nil {
		return store.JobRun{}, false, err
	}
	return s.enqueue(ctx, libraryID, tn.EnqueueJobOnce)
}

// Status is where a library's categorization stands.
type Status struct {
	// Unavailable is why the user cannot run one now, or nil.
	Unavailable error
	// Active is the queued or running job, if any.
	Active *store.JobRun
	// Judged and Kept count the groups judged so far by a running job, or
	// by a run that failed and that the next run continues.
	Judged, Kept int64
	// JudgedBefore counts the groups earlier runs judged and remember.
	// Remaining counts the groups found now that no run has judged, or that
	// gained an item since: what the next runs would judge.
	JudgedBefore, Remaining int
	// Next estimates the next run, when one can run, Quote is set and
	// groups remain.
	Next *Estimate
	// Last is the latest finished run with the tokens its calls used.
	Last *store.JobRunAIUsage
	// Stale is true when the library changed since its groups were last
	// counted: the counts and the estimate are from before, and a recount
	// is queued.
	Stale bool
}

// Status reports a library's categorization. A foreign library is
// store.ErrNotFound.
func (s *Service) Status(ctx context.Context, tn *store.Tenant, libraryID string) (Status, error) {
	var st Status
	lib, err := tn.Library(ctx, libraryID)
	if err != nil {
		return st, err
	}
	st.Unavailable = s.readyLibrary(ctx, tn, lib)
	if st.Unavailable != nil && !unavailable(st.Unavailable) {
		return st, st.Unavailable
	}
	run, err := tn.ActiveJobRun(ctx, JobType, []byte(libraryID))
	switch {
	case err == nil:
		st.Active = &run
	case !errors.Is(err, store.ErrNotFound):
		return st, err
	}
	if st.Judged, st.Kept, err = tn.CategorizeProgress(ctx, libraryID); err != nil {
		return st, err
	}
	// The groups come from the library's summary, which a background job
	// counts; reading the whole library here took seconds on a large one.
	sum, err := tn.CategorizeSummary(ctx, libraryID)
	if err != nil {
		return st, err
	}
	var next []candidates.Group
	if len(sum.Next) > 0 {
		if err := json.Unmarshal(sum.Next, &next); err != nil {
			return st, fmt.Errorf("decode categorize summary: %w", err)
		}
	}
	size, err := s.batchSize(ctx)
	if err != nil {
		return st, err
	}
	// A summary counted before an admin raised the batch size keeps too
	// few groups to estimate the next run: count again.
	// The recount is queued in the background (RunRecounts): queueing it is
	// a write, and on a large library a sync's writes would hold this read
	// up behind them.
	if sum.Stale || len(next) < min(sum.Unjudged, 2*size) {
		st.Stale = true
		s.recounts.ask(recount{userID: tn.UserID(), libraryID: libraryID})
	}
	// A stopped run's groups are judged but not remembered until it stages.
	left := sum.Unjudged - int(st.Judged)
	st.JudgedBefore, st.Remaining = sum.JudgedBefore, max(0, left)
	if st.Unavailable == nil && s.Quote != nil && left > 0 && int(st.Judged) < len(next) {
		if q, err := s.Quote(ctx); err == nil {
			// The stopped run's groups are most likely the first unjudged.
			batch := next[st.Judged:][:min(size-int(st.Judged), left, len(next)-int(st.Judged))]
			key := estimateKey{tn.UserID(), libraryID, sum.ComputedAt, st.Judged, len(batch), q.ContextTokens}
			e, ok := s.estimates.get(key)
			if !ok {
				byID, err := s.groupItems(ctx, tn, libraryID, batch)
				if err != nil {
					return st, err
				}
				e = estimate(promptsFor(lib.MediaType), batch, byID, q.ContextTokens)
				s.estimates.put(key, e)
			}
			e.Price = q.Price
			st.Next = &e
		}
	}
	last, err := tn.LastJobRunAIUsage(ctx, JobType, []byte(libraryID), ai.ModelRoleCategorize)
	switch {
	case err == nil:
		st.Last = &last
	case !errors.Is(err, store.ErrNotFound):
		return st, err
	}
	return st, nil
}

// SummaryJobType counts a library's groups in the background and saves them
// as its categorize summary, which Status reads. Its payload is the library
// ID.
const SummaryJobType = "summary.categorize"

// recount names a library whose summary Status found stale.
type recount struct{ userID, libraryID string }

// recountQueue carries recounts from Status to RunRecounts. It is bounded:
// when it is full a request is dropped, and the next Status of that library,
// still stale, asks again. The zero value is ready.
type recountQueue struct {
	once sync.Once
	ch   chan recount
}

// maxRecounts bounds recountQueue.
const maxRecounts = 64

func (q *recountQueue) c() chan recount {
	q.once.Do(func() { q.ch = make(chan recount, maxRecounts) })
	return q.ch
}

func (q *recountQueue) ask(r recount) {
	select {
	case q.c() <- r:
	default:
	}
}

// RunRecounts queues the recounts Status asks for until ctx is done. A
// failure is passed to onError, if set, and the next request goes on.
func (s *Service) RunRecounts(ctx context.Context, onError func(error)) {
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-s.recounts.c():
			if err := s.queueRecount(ctx, r); err != nil && onError != nil && ctx.Err() == nil {
				onError(err)
			}
		}
	}
}

// QueueAskedRecounts queues, on the calling goroutine, the recounts Status
// has asked for that RunRecounts has not taken yet. Tests call it in place
// of running RunRecounts.
func (s *Service) QueueAskedRecounts(ctx context.Context) error {
	for {
		select {
		case r := <-s.recounts.c():
			if err := s.queueRecount(ctx, r); err != nil {
				return err
			}
		default:
			return nil
		}
	}
}

// queueRecount queues a recount of the library unless one is queued or
// running. It looks first, so a page polling a stale status does not take
// a write each time.
func (s *Service) queueRecount(ctx context.Context, r recount) error {
	tn, err := s.Store.Tenant(ctx, r.userID)
	if errors.Is(err, store.ErrNotFound) {
		return nil // The user is gone.
	}
	if err != nil {
		return err
	}
	if _, err := tn.ActiveJobRun(ctx, SummaryJobType, []byte(r.libraryID)); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	_, _, err = s.enqueueSummary(ctx, tn, r.libraryID)
	return err
}

// enqueueSummary queues a count of the library's groups, unless one is
// already queued or running.
func (s *Service) enqueueSummary(ctx context.Context, tn *store.Tenant, libraryID string) (store.JobRun, bool, error) {
	run, started, err := tn.EnqueueJobOnce(ctx, SummaryJobType, []byte(libraryID))
	if err != nil {
		return store.JobRun{}, false, fmt.Errorf("queue categorize summary: %w", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// Summarize is the job handler for SummaryJobType. It reads the library as
// a run would, finds its groups and saves how many no run has judged, with
// the first of them for the estimate, against the inputs count it read
// first: a change while it counts leaves the summary stale, and the next
// Status queues another count.
func (s *Service) Summarize(ctx context.Context, j *jobs.Job) error {
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("summary owner", err)
	}
	libraryID := string(j.Payload)
	inputs, err := tn.CategorizeInputs(ctx, libraryID)
	if err != nil {
		return permanentIfNotFound("summary library", err)
	}
	in, err := LibraryInput(ctx, tn, libraryID)
	if err != nil {
		return err
	}
	verdicts, err := tn.CategorizeVerdicts(ctx, libraryID)
	if err != nil {
		return err
	}
	groups := candidates.Discover(in)
	unjudged := candidates.Unjudged(groups, verdicts)
	size, err := s.batchSize(ctx)
	if err != nil {
		return err
	}
	// A stopped run's judged groups come first, so keep two batches.
	next := make([]candidates.Group, 0, min(len(unjudged), 2*size))
	for _, g := range unjudged[:cap(next)] {
		next = append(next, groups[g])
	}
	enc, err := json.Marshal(next)
	if err != nil {
		return fmt.Errorf("encode categorize summary: %w", err)
	}
	return tn.SaveCategorizeSummary(ctx, libraryID, inputs, store.CategorizeSummary{
		Unjudged: len(unjudged), JudgedBefore: len(verdicts), Next: enc,
	})
}

// groupItems reads the items of groups, by ID, as the candidate engine sees
// them.
func (s *Service) groupItems(ctx context.Context, tn *store.Tenant, libraryID string, groups []candidates.Group) (map[string]candidates.Item, error) {
	var ids []string
	for _, g := range groups {
		ids = append(ids, g.Items...)
	}
	items, err := tn.LibraryItemsByID(ctx, libraryID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]candidates.Item, len(items))
	for _, it := range items {
		byID[it.ID] = candidateItem(it)
	}
	return byID, nil
}

// batchSize is how many groups a run judges, at most: BatchSize when set,
// otherwise the instance setting.
func (s *Service) batchSize(ctx context.Context) (int, error) {
	if s.BatchSize > 0 {
		return s.BatchSize, nil
	}
	return s.Store.CategorizeBatchSize(ctx)
}

func itemsByID(in candidates.Library) map[string]candidates.Item {
	items := make(map[string]candidates.Item, len(in.Items))
	for _, it := range in.Items {
		items[it.ID] = it
	}
	return items
}

// AfterSync queues a categorization of each library of libraryIDs that a
// sync of the connection just read, when an admin turned on categorizing after each sync,
// Plex reports the user as its owner and a categorize model is picked.
// Otherwise it does nothing: by default nothing categorizes on its own. A library with proposals from
// an earlier run still waiting for review is left alone, so syncs do not
// fill the review queue while nobody is looking: the next batch is the
// user's to ask for. Once the semantic index exists (an embed model is
// picked), a library with no ready index waits for its first one:
// AfterIndex queues it then.
func (s *Service) AfterSync(ctx context.Context, tn *store.Tenant, connectionID string, libraryIDs []string) error {
	if on, err := s.Store.CategorizeAfterSync(ctx); err != nil || !on {
		return err
	}
	err := s.ready(ctx, tn, connectionID)
	if errors.Is(err, ErrServerOwnerRequired) || errors.Is(err, ErrNoModel) {
		return nil
	}
	if err != nil {
		return err
	}
	_, _, err = s.Store.AIRoleProvider(ctx, ai.ModelRoleEmbed)
	indexed := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	libs, err := tn.Libraries(ctx)
	if err != nil {
		return err
	}
	for _, l := range libs {
		if !slices.Contains(libraryIDs, l.ID) || l.SyncedAt.IsZero() || !l.Enabled {
			continue
		}
		if indexed {
			_, err := tn.ReadyEmbeddingIndex(ctx, l.ID)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
		}
		if err := s.queueUnlessWaiting(ctx, tn, l.ID); err != nil {
			return err
		}
	}
	return nil
}

// AfterIndex queues a categorization of a library whose first ready index
// was just published, under the same conditions as AfterSync: the sync that
// came before it waited for the index.
func (s *Service) AfterIndex(ctx context.Context, tn *store.Tenant, libraryID string) error {
	if on, err := s.Store.CategorizeAfterSync(ctx); err != nil || !on {
		return err
	}
	lib, err := tn.Library(ctx, libraryID)
	if err != nil {
		return err
	}
	err = s.readyLibrary(ctx, tn, lib)
	if unavailable(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.queueUnlessWaiting(ctx, tn, libraryID)
}

// queueUnlessWaiting queues a categorization of the library unless auto
// proposals of an earlier run wait for review. The run records that
// Mithrandir queued it on its own, so Home can say it ran after a sync.
func (s *Service) queueUnlessWaiting(ctx context.Context, tn *store.Tenant, libraryID string) error {
	waiting, err := tn.AutoProposalsInReview(ctx, libraryID)
	if err != nil || waiting > 0 {
		return err
	}
	_, _, err = s.enqueue(ctx, libraryID, tn.EnqueueScheduledJobOnce)
	return err
}

// unavailable reports whether err is a reason the user cannot categorize
// now, rather than a failure.
func unavailable(err error) bool {
	return errors.Is(err, ErrServerOwnerRequired) || errors.Is(err, ErrNoModel) || errors.Is(err, ErrLibraryDisabled)
}

// readyLibrary checks that the library is enabled and ready's conditions.
func (s *Service) readyLibrary(ctx context.Context, tn *store.Tenant, lib store.Library) error {
	if !lib.Enabled {
		return ErrLibraryDisabled
	}
	return s.ready(ctx, tn, lib.ConnectionID)
}

// ready checks that the user owns the connection's server and that a
// categorize model is picked.
func (s *Service) ready(ctx context.Context, tn *store.Tenant, connectionID string) error {
	conn, err := tn.PlexConnection(ctx, connectionID)
	if err != nil {
		return err
	}
	if conn.Role != store.PlexRoleOwner {
		return ErrServerOwnerRequired
	}
	_, _, err = s.Store.AIRoleProvider(ctx, ai.ModelRoleCategorize)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNoModel
	}
	return err
}

func (s *Service) enqueue(ctx context.Context, libraryID string,
	once func(context.Context, string, []byte) (store.JobRun, bool, error)) (store.JobRun, bool, error) {
	run, started, err := once(ctx, JobType, []byte(libraryID))
	if err != nil {
		return store.JobRun{}, false, fmt.Errorf("queue categorization: %w", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// Run is the job handler for JobType. It judges one batch: the strongest
// groups that no run has judged yet, or that gained an item since they were
// judged. Progress counts groups judged out of the batch. It first takes
// over the results of an earlier failed run of the library, which count
// toward the batch, and skips every group that has a result.
func (s *Service) Run(ctx context.Context, j *jobs.Job) error {
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("categorize owner", err)
	}
	libraryID := string(j.Payload)
	lib, err := tn.Library(ctx, libraryID)
	if err != nil {
		return permanentIfNotFound("categorize library", err)
	}
	conn, err := tn.PlexConnection(ctx, lib.ConnectionID)
	if err != nil {
		return permanentIfNotFound("categorize connection", err)
	}
	if conn.Role != store.PlexRoleOwner {
		return jobs.Permanent(ErrServerOwnerRequired)
	}
	if !lib.Enabled {
		return nil // The library was turned off since the job was queued.
	}
	if err := tn.AdoptCategorizeResults(ctx, libraryID, j.ID); err != nil {
		return err
	}
	in, err := LibraryInput(ctx, tn, libraryID)
	if err != nil {
		return err
	}
	groups := candidates.Discover(in)
	saved, err := tn.CategorizeResults(ctx, j.ID)
	if err != nil {
		return err
	}
	done := make(map[string]bool, len(saved))
	for _, r := range saved {
		done[r.GroupKey] = true
	}
	verdicts, err := tn.CategorizeVerdicts(ctx, libraryID)
	if err != nil {
		return err
	}
	judged := 0
	for _, g := range groups {
		if done[g.Key] {
			judged++
		}
	}
	size, err := s.batchSize(ctx)
	if err != nil {
		return err
	}
	batch := map[int]bool{}
	for _, i := range candidates.Unjudged(groups, verdicts) {
		if !done[groups[i].Key] && judged+len(batch) < size {
			batch[i] = true
		}
	}
	total := int64(judged + len(batch))
	if err := j.Progress(ctx, int64(judged), total); err != nil {
		return err
	}
	if len(batch) > 0 {
		order := make([]int, 0, len(batch))
		for i := range groups {
			if batch[i] {
				order = append(order, i)
			}
		}
		model, err := s.model(ctx)
		if err != nil {
			return err
		}
		err = judgeAll(ctx, model, promptsFor(in.MediaType), groups, order, itemsByID(in), func(i int, res store.CategorizeResult) error {
			res.JobID, res.LibraryID, res.Position = j.ID, libraryID, i
			if err := tn.SaveCategorizeResult(ctx, res); err != nil {
				return err
			}
			judged++
			return j.Progress(ctx, int64(judged), total)
		})
		if err != nil {
			return err
		}
	}
	waiting, err := waitingAdditions(ctx, tn, groups)
	if err != nil {
		return err
	}
	_, _, err = tn.StageCategorizeRun(ctx, libraryID, j.ID, stage(groups, in, verdicts, func(outputID, itemID string) bool {
		return waiting[outputID+"/"+itemID]
	}))
	return err
}

// stage is how a run ends. Every group the run found is remembered if it
// was judged. Of the kept results, each is first checked against those
// groups, because a result saved by an earlier, failed run may be stale: its
// group may now match a proposal, or a sync may have removed some of its
// items. Only a result whose group is still a candidate goes on, with the
// items still in that group, and only if at least MinItems remain. Then
// candidates.Consolidate makes each collection one proposal.
//
// A result that belongs to a proposal in review adds its items to it. judged
// is what earlier runs remember: an item the result's group already had when
// it was last judged is not added, because the model left it out then or the
// user has removed it since.
//
// A kept addition becomes a proposal to add its films to its managed
// collection, leaving out those judged before and those that waiting(output,
// item) reports a proposal already waits to add.
func stage(groups []candidates.Group, lib candidates.Library, judged map[string][]string, waiting func(outputID, itemID string) bool) store.CategorizeStage {
	found := make(map[string][]string, len(groups))
	into := map[string]candidates.Group{}
	for _, g := range groups {
		found[g.Key] = g.Items
		if g.Into != "" {
			into[g.Key] = g
		}
	}
	titles := make(map[string]string, len(lib.Items))
	for _, it := range lib.Items {
		titles[it.ID] = it.Title
	}
	pick := func(results []store.CategorizeResult) []store.CategorizeResult {
		var current, additions []store.CategorizeResult
		var kept []candidates.Kept
		for _, r := range results {
			in, ok := found[r.GroupKey]
			if !ok {
				continue
			}
			r.ItemIDs = slices.DeleteFunc(slices.Clone(r.ItemIDs), func(id string) bool { return !slices.Contains(in, id) })
			if g, ok := into[r.GroupKey]; ok {
				r.ItemIDs = slices.DeleteFunc(r.ItemIDs, func(id string) bool {
					return slices.Contains(judged[r.GroupKey], id) || waiting(g.Into, id)
				})
				if len(r.ItemIDs) > 0 {
					r.OutputID, r.Title = g.Into, additionTitle(r.ItemIDs, titles, g.IntoTitle, lib.MediaType)
					additions = append(additions, r)
				}
				continue
			}
			if len(r.ItemIDs) < candidates.MinItems {
				continue
			}
			current = append(current, r)
			kept = append(kept, candidates.Kept{Type: proposals.Type(r.Type), Title: r.Title, Items: r.ItemIDs})
		}
		var out []store.CategorizeResult
		for _, s := range candidates.Consolidate(kept, lib) {
			r := current[s.Index]
			r.ItemIDs, r.ProposalID = s.Items, s.Into
			if s.Into != "" {
				seen := judged[r.GroupKey]
				r.ItemIDs = slices.DeleteFunc(slices.Clone(s.Items), func(id string) bool { return slices.Contains(seen, id) })
				if len(r.ItemIDs) == 0 {
					continue
				}
			}
			out = append(out, r)
		}
		return append(out, additions...)
	}
	return store.CategorizeStage{Groups: found, Pick: pick}
}

// additionTitle names a proposal to add films or shows to a collection:
// "Add Heat to Crime" or "Add 2 movies to Crime", cut to
// candidates.MaxTitle.
func additionTitle(items []string, titles map[string]string, collection, mediaType string) string {
	title := fmt.Sprintf("Add %s to %s", media.Of(mediaType).Count(len(items)), collection)
	if len(items) == 1 {
		title = fmt.Sprintf("Add %s to %s", titles[items[0]], collection)
	}
	if r := []rune(title); len(r) > candidates.MaxTitle {
		title = string(r[:candidates.MaxTitle-3]) + "..."
	}
	return title
}

// waitingAdditions reads which films of the additions a proposal already
// waits to add to their collection, as "output ID/item ID".
func waitingAdditions(ctx context.Context, tn *store.Tenant, groups []candidates.Group) (map[string]bool, error) {
	out := map[string]bool{}
	for _, g := range groups {
		if g.Into == "" {
			continue
		}
		for _, id := range g.Items {
			w, err := tn.AddProposalWaiting(ctx, g.Into, id)
			if err != nil {
				return nil, err
			}
			out[g.Into+"/"+id] = w
		}
	}
	return out, nil
}

func (s *Service) model(ctx context.Context) (ai.Model, error) {
	m, err := s.Model(ctx)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, jobs.Permanent(ErrNoModel)
	case errors.Is(err, ai.ErrInvalidSettings), errors.Is(err, ai.ErrTypeUnsupported):
		return nil, jobs.Permanent(fmt.Errorf("categorize model: %w", err))
	case err != nil:
		return nil, fmt.Errorf("categorize model: %w", err)
	}
	return m, nil
}

// Source is the scoped catalog data LibraryInput reads. A *store.Tenant is
// one.
type Source interface {
	LibraryItems(ctx context.Context, libraryID string) ([]store.LibraryItem, error)
	PlexCollections(ctx context.Context, libraryID string) ([]store.PlexCollection, error)
	LibraryProposalItems(ctx context.Context, libraryID string) ([]store.ProposalItems, error)
	LibraryManagedOutputs(ctx context.Context, libraryID string) ([]store.ManagedOutput, error)
}

// LibraryInput reads what the candidate engine needs: the library's live
// items, all of its Plex collections, and every proposal of the library with
// its items. A collection Mithrandir manages is one of them, with its output
// ID, so a series can grow into it: an adopted one has no proposal, and one
// Mithrandir made may have gained films since. A collection proposal that is
// still staged is open: it can take more items. Auto-categorization and the
// chat's suggest_candidates tool both read the library through it.
func LibraryInput(ctx context.Context, tn Source, libraryID string) (candidates.Library, error) {
	var in candidates.Library
	items, err := tn.LibraryItems(ctx, libraryID)
	if err != nil {
		return in, err
	}
	byKey := make(map[string]string, len(items))
	for _, it := range items {
		if !it.DeletedAt.IsZero() {
			continue
		}
		byKey[it.RatingKey] = it.ID
		in.MediaType = it.MediaType // A library's items all have its media type.
		in.Items = append(in.Items, candidateItem(it))
	}
	cols, err := tn.PlexCollections(ctx, libraryID)
	if err != nil {
		return in, err
	}
	outs, err := tn.LibraryManagedOutputs(ctx, libraryID)
	if err != nil {
		return in, err
	}
	managed := map[string]string{} // rating key -> output ID
	for _, o := range outs {
		if o.Kind == string(proposals.TargetCollection) && o.RatingKey != "" {
			managed[o.RatingKey] = o.ID
		}
	}
	for _, c := range cols {
		col := candidates.Collection{ID: c.RatingKey, Title: c.Title, OutputID: managed[c.RatingKey]}
		for _, k := range c.ItemRatingKeys {
			if id, ok := byKey[k]; ok {
				col.Items = append(col.Items, id)
			}
		}
		in.Collections = append(in.Collections, col)
	}
	existing, err := tn.LibraryProposalItems(ctx, libraryID)
	if err != nil {
		return in, err
	}
	for _, p := range existing {
		in.Existing = append(in.Existing, candidates.Existing{
			ID: p.ID, Type: proposals.Type(p.Type), Title: p.Title, Items: p.ItemIDs,
			Open: p.State == string(proposals.Staged) && p.Target == string(proposals.TargetCollection),
		})
	}
	return in, nil
}

// candidateItem is an item as the candidate engine sees it.
func candidateItem(it store.LibraryItem) candidates.Item {
	return candidates.Item{
		ID: it.ID, Title: it.Title, Year: it.Year, Genres: it.Genres, Directors: it.Directors,
		Actors: it.Cast, Studio: it.Studio, Labels: it.Labels, Summary: it.Summary, Seasons: it.Seasons,
	}
}

// prompts are the fixed parts of a library's categorize calls, in the
// words of its kind (see media.Kind).
type prompts struct {
	// system starts every call about a group, and addition every call
	// about an addition (see candidates.Group.Into), with additionQuestion
	// after its evidence.
	system, addition, additionQuestion string
	// questions is what the model is asked about a group, by the group's
	// type. A group that shares a real trait is nearly always kept when the
	// question is only whether it makes a good collection, so each question
	// names what would make this kind of group a bad one.
	questions map[proposals.Type]string
}

// kindPrompts are the prompts of each kind of library, by media type. A
// kind's questions name what would make a group of its items a bad one.
var kindPrompts = map[string]prompts{
	media.Movie.Type: newPrompts(media.Movie, map[proposals.Type]string{
		proposals.TypeSeries:   "Are they one movie series or franchise? Leave out any movie that only has a similar title.",
		proposals.TypeDirector: "Is this a director whose movies people look for by name?",
		proposals.TypeStudio:   "Is this a studio people look for by name, with a style of its own, and not only the company that paid for or released the movies?",
		proposals.TypeLabel:    labelQuestion,
	}),
	media.Show.Type: newPrompts(media.Show, map[proposals.Type]string{
		proposals.TypeSeries:   "Are they one franchise: a show with its spin-offs, sequels or remakes? Leave out any show that only has a similar title.",
		proposals.TypeDirector: "Is this a director whose shows people look for by name?",
		proposals.TypeStudio:   "Is this a network or streaming service people look for by name, with a style of its own, and not only the company that made or aired the shows?",
		proposals.TypeLabel:    labelQuestion,
	}),
}

const labelQuestion = "The library's owner set this label. Is it something to browse by, and not a note such as a quality or to-watch tag?"

// promptsFor returns the prompts of a library of the media type.
func promptsFor(mediaType string) prompts { return kindPrompts[media.Of(mediaType).Type] }

func newPrompts(w media.Kind, questions map[proposals.Type]string) prompts {
	return prompts{
		system: `You help organize a ` + w.Library + ` into collections. You get one candidate group: a line saying what its ` + w.Many + ` share, a question about them, then one line per ` + w.One + ` that starts with its number.
Answer the question with JSON only:
- keep: true if the answer is yes. false if it is no, or if the ` + w.Many + ` only belong together for another reason than the one given.
- members: the numbers of the ` + w.Many + ` that belong. Use only numbers from the list, each once. You may leave ` + w.Many + ` out but never add any. Keep at least 2.
- title: a short collection title, at most 80 characters. Name what they share, without the word collection: "Evangelion", not "Evangelion Collection".
- type: what the ` + w.Many + ` you kept have in common, one of ` + typeList() + `.
- reason: one sentence on why.`,
		addition: `You help keep the collections of a ` + w.Library + ` complete. You get one collection the library already has, with some of the ` + w.Many + ` in it, then one line per ` + w.One + ` that might belong in it too, each starting with its number.
Answer with JSON only:
- keep: true if at least one listed ` + w.One + ` belongs in the collection. false if none does.
- members: the numbers of the ` + w.Many + ` that belong in it. Use only numbers from the list, each once.
- reason: one sentence on why.`,
		additionQuestion: "Which of these " + w.Many + " belong in that collection? Leave out any " + w.One + " that only has a similar title.",
		questions:        questions,
	}
}

// system is the fixed part of every call about the group.
func (p prompts) systemFor(g candidates.Group) string {
	if g.Into != "" {
		return p.addition
	}
	return p.system
}

// ask is the lines of a prompt before the cards: the group's evidence and
// the question for its type.
func (p prompts) ask(g candidates.Group) string {
	if g.Into != "" {
		return g.Evidence + ". " + p.additionQuestion
	}
	return g.Evidence + ". " + p.questions[g.Type]
}

func typeList() string {
	names := make([]string, len(proposals.Types))
	for i, t := range proposals.Types {
		names[i] = string(t)
	}
	return strings.Join(names, ", ")
}

// answerTokens is room for the answer schema, which a host without native
// schema output receives as prompt instructions.
const answerTokens = 150

// errNotJSON is the validation error for a reply that is not the answer
// schema.
var errNotJSON = errors.New("the reply was not JSON in the requested format")

// judge asks the model about one group, retrying once with the validation
// error when the answer is invalid. A kept group keeps its own type, and an
// answer that keeps it as another type is a drop (see candidates.Validate).
// An addition is kept with the films that belong in its collection, under
// the collection's title. Any other kept group's title is cleaned (see
// proposals.CleanTitle). A group whose answer is invalid twice, or that
// does not fit the context window, is skipped with the reason. Only a
// failed call is an error.
func judge(ctx context.Context, m ai.Model, p prompts, g candidates.Group, byID map[string]candidates.Item) (store.CategorizeResult, error) {
	res := store.CategorizeResult{GroupKey: g.Key, Outcome: store.CategorizeSkipped}
	items := make([]candidates.Item, 0, len(g.Items))
	for _, id := range g.Items {
		items = append(items, byID[id])
	}
	question, sys := p.ask(g), p.systemFor(g)
	budget := candidates.NewBudget(m.Capabilities().ContextTokens, candidates.EstimateTokens(sys+"\n"+question)+answerTokens)
	fit, ok := candidates.Fit(items, candidates.TierFor(budget.Window), budget.Items)
	if !ok {
		res.Reason = "the group does not fit the model's context window"
		return res, nil
	}
	answer := verdict(func(a candidates.Answer) (candidates.Verdict, error) {
		return candidates.Validate(a, g.Type, fit.Items)
	})
	if g.Into != "" {
		answer = verdict(func(a candidates.AdditionAnswer) (candidates.Verdict, error) {
			return candidates.ValidateAddition(a, g.Type, fit.Items)
		})
	}
	prompt := question + "\n\n" + fit.Cards
	var invalid error
	for range 2 {
		text := prompt
		if invalid != nil {
			text += "\n\nYour last answer was invalid: " + invalid.Error() + ". Answer again."
		}
		v, err := answer(ctx, m, ai.Request{System: sys, Messages: []ai.Message{{Role: ai.RoleUser, Text: text}}})
		switch {
		case errors.Is(err, ai.ErrInvalidOutput):
			invalid = errNotJSON
			continue
		case errors.Is(err, candidates.ErrInvalidAnswer):
			invalid = errors.New(strings.TrimPrefix(err.Error(), candidates.ErrInvalidAnswer.Error()+": "))
			continue
		case errors.Is(err, ai.ErrTokenCap):
			return res, jobs.Permanent(err)
		case err != nil:
			return res, fmt.Errorf("judge group %s: %w", g.Key, err)
		}
		res.Reason = v.Reason
		if !v.Keep {
			res.Outcome = store.CategorizeDropped
			return res, nil
		}
		if g.Into != "" {
			v.Title = g.IntoTitle
		} else {
			// The key names the group by its source, such as a studio,
			// whose own name may end in "Collection".
			_, name, _ := strings.Cut(g.Key, ":")
			v.Title = proposals.CleanTitle(v.Title, name)
		}
		res.Outcome, res.Type, res.Title, res.ItemIDs = store.CategorizeKept, string(v.Type), v.Title, v.Items
		return res, nil
	}
	res.Reason = invalid.Error()
	return res, nil
}

// judgeAll judges the groups at order, in that order, sending up to the
// model's ParallelCalls at a time: several to a cloud host, one at a time to
// a local model. It hands each result to save as it arrives, one at a time.
// The first failed call or save stops the calls not yet sent and is returned
// once the calls in flight end. Every result that arrived is saved, so a
// rerun takes them over.
func judgeAll(ctx context.Context, m ai.Model, p prompts, groups []candidates.Group, order []int, byID map[string]candidates.Item, save func(int, store.CategorizeResult) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	next := make(chan int, len(order))
	for _, i := range order {
		next <- i
	}
	close(next)
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		first error
	)
	for range min(max(1, m.Capabilities().ParallelCalls), len(order)) {
		wg.Go(func() {
			for i := range next {
				if ctx.Err() != nil {
					return
				}
				res, err := judge(ctx, m, p, groups[i], byID)
				mu.Lock()
				if err == nil {
					err = save(i, res)
				}
				if err != nil && first == nil {
					first = err
					stop()
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return first
}

// verdict asks the model for an answer of type A and checks it.
func verdict[A any](check func(A) (candidates.Verdict, error)) func(context.Context, ai.Model, ai.Request) (candidates.Verdict, error) {
	return func(ctx context.Context, m ai.Model, req ai.Request) (candidates.Verdict, error) {
		a, _, err := ai.Structured[A](ctx, m, req)
		if err != nil {
			return candidates.Verdict{}, err
		}
		return check(a)
	}
}

// permanentIfNotFound fails the job at once when what it works on is gone.
func permanentIfNotFound(what string, err error) error {
	err = fmt.Errorf("%s: %w", what, err)
	if errors.Is(err, store.ErrNotFound) {
		return jobs.Permanent(err)
	}
	return err
}
