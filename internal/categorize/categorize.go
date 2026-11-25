// Package categorize is auto-categorization: the proposals.categorize job.
// It runs the candidate engine over a library, asks the categorize model to
// judge one group per call, saves each validated answer as it arrives, and
// stages every kept group as one auto proposal run at the end. Nothing is
// written to Plex. See docs/specs/agent-context.md.
package categorize

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// JobType is the job type of a categorization. Its payload is the library ID.
const JobType = "proposals.categorize"

var (
	// ErrServerOwnerRequired means Plex does not report the user as the
	// server owner. Categorization proposes collections, which only the
	// owner manages.
	ErrServerOwnerRequired = errors.New("server_owner_required: only the server owner can auto-categorize its libraries")
	// ErrNoModel means no model is picked for the categorize role.
	ErrNoModel = errors.New("no model is picked for categorization; pick one in the model settings")
)

// Service starts categorizations and runs them as jobs.
type Service struct {
	Store *store.Store
	// Model returns the categorize role's model. It returns store.ErrNotFound
	// when no model is picked.
	Model func(ctx context.Context) (ai.Model, error)
	// Wake, if set, tells the job runner a job was queued.
	Wake func()
}

// Start queues a categorization of one of the user's libraries. If one is
// already queued or running, it returns that run and started is false. A
// foreign library is store.ErrNotFound.
func (s *Service) Start(ctx context.Context, tn *store.Tenant, libraryID string) (run store.JobRun, started bool, err error) {
	lib, err := tn.Library(ctx, libraryID)
	if err != nil {
		return store.JobRun{}, false, err
	}
	if err := s.ready(ctx, tn, lib.ConnectionID); err != nil {
		return store.JobRun{}, false, err
	}
	return s.enqueue(ctx, tn, libraryID)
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
}

// Status reports a library's categorization. A foreign library is
// store.ErrNotFound.
func (s *Service) Status(ctx context.Context, tn *store.Tenant, libraryID string) (Status, error) {
	var st Status
	lib, err := tn.Library(ctx, libraryID)
	if err != nil {
		return st, err
	}
	st.Unavailable = s.ready(ctx, tn, lib.ConnectionID)
	if st.Unavailable != nil && !errors.Is(st.Unavailable, ErrServerOwnerRequired) && !errors.Is(st.Unavailable, ErrNoModel) {
		return st, st.Unavailable
	}
	run, err := tn.ActiveJobRun(ctx, JobType, []byte(libraryID))
	switch {
	case err == nil:
		st.Active = &run
	case !errors.Is(err, store.ErrNotFound):
		return st, err
	}
	st.Judged, st.Kept, err = tn.CategorizeProgress(ctx, libraryID)
	return st, err
}

// AfterSync queues a categorization of each synced library of a connection
// that just synced, when Plex reports the user as its owner and a categorize
// model is picked. Otherwise it does nothing.
func (s *Service) AfterSync(ctx context.Context, tn *store.Tenant, connectionID string) error {
	err := s.ready(ctx, tn, connectionID)
	if errors.Is(err, ErrServerOwnerRequired) || errors.Is(err, ErrNoModel) {
		return nil
	}
	if err != nil {
		return err
	}
	libs, err := tn.Libraries(ctx)
	if err != nil {
		return err
	}
	for _, l := range libs {
		if l.ConnectionID != connectionID || l.SyncedAt.IsZero() {
			continue
		}
		if _, _, err := s.enqueue(ctx, tn, l.ID); err != nil {
			return err
		}
	}
	return nil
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

func (s *Service) enqueue(ctx context.Context, tn *store.Tenant, libraryID string) (store.JobRun, bool, error) {
	run, started, err := tn.EnqueueJobOnce(ctx, JobType, []byte(libraryID))
	if err != nil {
		return store.JobRun{}, false, fmt.Errorf("queue categorization: %w", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// Run is the job handler for JobType. Progress counts groups judged out of
// the groups found. It first takes over the results of an earlier failed
// run of the library, and skips every group that has a result.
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
	if err := tn.AdoptCategorizeResults(ctx, libraryID, j.ID); err != nil {
		return err
	}
	in, err := libraryInput(ctx, tn, libraryID)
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
	judged := 0
	for _, g := range groups {
		if done[g.Key] {
			judged++
		}
	}
	total := int64(len(groups))
	if err := j.Progress(ctx, int64(judged), total); err != nil {
		return err
	}
	items := make(map[string]candidates.Item, len(in.Items))
	for _, it := range in.Items {
		items[it.ID] = it
	}
	var model ai.Model
	for i, g := range groups {
		if done[g.Key] {
			continue
		}
		if model == nil {
			if model, err = s.model(ctx); err != nil {
				return err
			}
		}
		res, err := judge(ctx, model, g, items)
		if err != nil {
			return err
		}
		res.JobID, res.LibraryID, res.Position = j.ID, libraryID, i
		if err := tn.SaveCategorizeResult(ctx, res); err != nil {
			return err
		}
		judged++
		if err := j.Progress(ctx, int64(judged), total); err != nil {
			return err
		}
	}
	_, _, err = tn.StageCategorizeRun(ctx, libraryID, j.ID, current(groups))
	return err
}

// current checks a kept result against the groups found in this run before
// it is staged. A result saved by an earlier, failed run may be stale: its
// group may now match a proposal, or a sync may have removed some of its
// items. Only a result whose group is still a candidate is staged, with the
// items that are still in that group, and only if at least MinItems remain.
func current(groups []candidates.Group) func(store.CategorizeResult) (store.CategorizeResult, bool) {
	members := make(map[string]map[string]bool, len(groups))
	for _, g := range groups {
		in := make(map[string]bool, len(g.Items))
		for _, id := range g.Items {
			in[id] = true
		}
		members[g.Key] = in
	}
	return func(r store.CategorizeResult) (store.CategorizeResult, bool) {
		in, ok := members[r.GroupKey]
		if !ok {
			return r, false
		}
		var items []string
		for _, id := range r.ItemIDs {
			if in[id] {
				items = append(items, id)
			}
		}
		r.ItemIDs = items
		return r, len(items) >= candidates.MinItems
	}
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

// libraryInput reads what the candidate engine needs: the library's live
// items, its Plex collections other than Mithrandir's own outputs, and the
// items every proposal of the library already covers.
func libraryInput(ctx context.Context, tn *store.Tenant, libraryID string) (candidates.Library, error) {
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
		in.Items = append(in.Items, candidates.Item{
			ID: it.ID, Title: it.Title, Year: it.Year, Genres: it.Genres, Directors: it.Directors,
			Actors: it.Cast, Studio: it.Studio, Labels: it.Labels, Summary: it.Summary,
		})
	}
	outs, err := tn.ManagedOutputs(ctx)
	if err != nil {
		return in, err
	}
	managed := map[string]bool{}
	for _, o := range outs {
		if o.LibraryID == libraryID && o.Kind == string(proposals.TargetCollection) {
			managed[o.RatingKey] = true
		}
	}
	cols, err := tn.PlexCollections(ctx, libraryID)
	if err != nil {
		return in, err
	}
	for _, c := range cols {
		if managed[c.RatingKey] {
			continue
		}
		col := candidates.Collection{ID: c.RatingKey, Title: c.Title}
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
		in.Existing = append(in.Existing, candidates.Existing{Type: proposals.Type(p.Type), Items: p.ItemIDs})
	}
	return in, nil
}

// systemPrompt is the fixed part of every categorize call.
var systemPrompt = `You help organize a movie library into collections. You get one candidate group: a line saying why its movies were grouped, then one line per movie that starts with its number.
Decide whether the group makes a good collection, and answer with JSON only:
- keep: true for a good collection, false if the grouping is a coincidence or too vague.
- members: the numbers of the movies that belong. Use only numbers from the list, each once. You may leave movies out but never add any. Keep at least 2.
- title: a short collection title, at most 80 characters.
- type: one of ` + typeList() + `.
- reason: one sentence on why.`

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
// error when the answer is invalid. A group whose answer is invalid twice,
// or that does not fit the context window, is skipped with the reason. Only
// a failed call is an error.
func judge(ctx context.Context, m ai.Model, g candidates.Group, byID map[string]candidates.Item) (store.CategorizeResult, error) {
	res := store.CategorizeResult{GroupKey: g.Key, Outcome: store.CategorizeSkipped}
	items := make([]candidates.Item, 0, len(g.Items))
	for _, id := range g.Items {
		items = append(items, byID[id])
	}
	evidence := g.Evidence + "."
	budget := candidates.NewBudget(m.Capabilities().ContextTokens, candidates.EstimateTokens(systemPrompt+"\n"+evidence)+answerTokens)
	fit, ok := candidates.Fit(items, candidates.TierFor(budget.Window), budget.Items)
	if !ok {
		res.Reason = "the group does not fit the model's context window"
		return res, nil
	}
	prompt := evidence + "\n\n" + fit.Cards
	var invalid error
	for range 2 {
		text := prompt
		if invalid != nil {
			text += "\n\nYour last answer was invalid: " + invalid.Error() + ". Answer again."
		}
		a, _, err := ai.Structured[candidates.Answer](ctx, m, ai.Request{
			System: systemPrompt, Messages: []ai.Message{{Role: ai.RoleUser, Text: text}},
		})
		switch {
		case errors.Is(err, ai.ErrInvalidOutput):
			invalid = errNotJSON
			continue
		case errors.Is(err, ai.ErrTokenCap):
			return res, jobs.Permanent(err)
		case err != nil:
			return res, fmt.Errorf("judge group %s: %w", g.Key, err)
		}
		v, err := candidates.Validate(a, fit.Items)
		if err != nil {
			invalid = errors.New(strings.TrimPrefix(err.Error(), candidates.ErrInvalidAnswer.Error()+": "))
			continue
		}
		res.Reason = v.Reason
		if !v.Keep {
			res.Outcome = store.CategorizeDropped
			return res, nil
		}
		res.Outcome, res.Type, res.Title, res.ItemIDs = store.CategorizeKept, string(v.Type), v.Title, v.Items
		return res, nil
	}
	res.Reason = invalid.Error()
	return res, nil
}

// permanentIfNotFound fails the job at once when what it works on is gone.
func permanentIfNotFound(what string, err error) error {
	err = fmt.Errorf("%s: %w", what, err)
	if errors.Is(err, store.ErrNotFound) {
		return jobs.Permanent(err)
	}
	return err
}
