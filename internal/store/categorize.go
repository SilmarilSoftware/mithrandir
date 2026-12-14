package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// Outcomes of a judged candidate group.
const (
	CategorizeKept    = "kept"
	CategorizeDropped = "dropped"
	CategorizeSkipped = "skipped"
)

// CategorizeResult is one judged candidate group of an auto-categorization
// job. Type, Title and ItemIDs are set when the group was kept. Reason is the
// model's reason, or why the group was skipped. ProposalID and OutputID are
// not saved: CategorizeStage.Pick sets ProposalID on a result whose items
// join that proposal instead of becoming a new one, and OutputID on one that
// is a proposal to add its items to that managed collection.
type CategorizeResult struct {
	JobID, GroupKey, LibraryID string
	Position                   int
	Outcome                    string
	Type, Title, Reason        string
	ItemIDs                    []string
	ProposalID, OutputID       string
}

// ProposalItems is a proposal with its items.
type ProposalItems struct {
	ID, Type, Title, State, Target string
	ItemIDs                        []string
}

// CategorizeStage is what a run decides when it stages.
type CategorizeStage struct {
	// Groups maps the key of each group the run found to the group's items.
	// A judged group that is in it is remembered with them, so later runs
	// skip it until it gains an item.
	Groups map[string][]string
	// Pick sees the kept results, in judging order, and returns the ones to
	// stage, in the order to stage them. It may change their items, and set
	// ProposalID to add them to a proposal in review.
	Pick func([]CategorizeResult) []CategorizeResult
}

// AdoptCategorizeResults moves the library's results from earlier jobs to
// jobID, so a job that follows a failed one skips what that one judged.
func (t *Tenant) AdoptCategorizeResults(ctx context.Context, libraryID, jobID string) error {
	err := t.s.q.AdoptCategorizeResults(ctx, db.AdoptCategorizeResultsParams{JobID: jobID, LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return fmt.Errorf("adopt categorize results: %w", err)
	}
	return nil
}

// SaveCategorizeResult records one judged group. A group the job already
// saved keeps its first result. A foreign library is ErrNotFound.
func (t *Tenant) SaveCategorizeResult(ctx context.Context, r CategorizeResult) error {
	items, err := json.Marshal(nonNilIDs(r.ItemIDs))
	if err != nil {
		return fmt.Errorf("encode categorize result items: %w", err)
	}
	n, err := t.s.q.SaveCategorizeResult(ctx, db.SaveCategorizeResultParams{
		JobID: r.JobID, GroupKey: r.GroupKey, Position: int64(r.Position), Outcome: r.Outcome,
		Type: r.Type, Title: r.Title, Reason: r.Reason, ItemIds: string(items), Now: t.s.nowMillis(),
		LibraryID: r.LibraryID, UserID: t.userID,
	})
	if err != nil {
		return fmt.Errorf("save categorize result: %w", err)
	}
	if n == 0 {
		// Either the group was saved already or the library is not theirs.
		if _, err := t.Library(ctx, r.LibraryID); err != nil {
			return err
		}
	}
	return nil
}

// CategorizeVerdicts returns, for each group of the library that was ever
// judged, the items the group had when it was last judged.
func (t *Tenant) CategorizeVerdicts(ctx context.Context, libraryID string) (map[string][]string, error) {
	rows, err := t.s.q.ListCategorizeVerdicts(ctx, db.ListCategorizeVerdictsParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list categorize verdicts: %w", err)
	}
	out := make(map[string][]string, len(rows))
	for _, r := range rows {
		var items []string
		if err := json.Unmarshal([]byte(r.ItemIds), &items); err != nil {
			return nil, fmt.Errorf("decode categorize verdict items: %w", err)
		}
		out[r.GroupKey] = items
	}
	return out, nil
}

// AutoProposalsInReview counts the library's staged proposals that came
// from auto-categorization.
func (t *Tenant) AutoProposalsInReview(ctx context.Context, libraryID string) (int64, error) {
	n, err := t.s.q.CountAutoProposalsInReview(ctx, db.CountAutoProposalsInReviewParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return 0, fmt.Errorf("count auto proposals in review: %w", err)
	}
	return n, nil
}

// CategorizeResults lists a job's results in judging order.
func (t *Tenant) CategorizeResults(ctx context.Context, jobID string) ([]CategorizeResult, error) {
	return t.categorizeResults(ctx, t.s.q, jobID)
}

func (t *Tenant) categorizeResults(ctx context.Context, q *db.Queries, jobID string) ([]CategorizeResult, error) {
	rows, err := q.ListCategorizeResults(ctx, db.ListCategorizeResultsParams{JobID: jobID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list categorize results: %w", err)
	}
	out := make([]CategorizeResult, 0, len(rows))
	for _, r := range rows {
		res := CategorizeResult{
			JobID: r.JobID, GroupKey: r.GroupKey, LibraryID: r.LibraryID, Position: int(r.Position),
			Outcome: r.Outcome, Type: r.Type, Title: r.Title, Reason: r.Reason,
		}
		if err := json.Unmarshal([]byte(r.ItemIds), &res.ItemIDs); err != nil {
			return nil, fmt.Errorf("decode categorize result items: %w", err)
		}
		out = append(out, res)
	}
	return out, nil
}

// CategorizeProgress counts the library's judged groups and those kept.
func (t *Tenant) CategorizeProgress(ctx context.Context, libraryID string) (judged, kept int64, err error) {
	row, err := t.s.q.CountCategorizeResults(ctx, db.CountCategorizeResultsParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return 0, 0, fmt.Errorf("count categorize results: %w", err)
	}
	return row.Judged, row.Kept, nil
}

// StageCategorizeRun ends a run, in one transaction: it remembers the verdict
// of each judged group the run still finds, turns the kept results st.Pick
// returns into one auto proposal run of collection proposals and proposals
// to add films to a managed collection, or adds their items to a proposal in
// review, and deletes the library's results. A proposal that left review
// takes nothing. With nothing staged it creates no
// run and returns a zero ProposalRun. staged counts new proposals.
func (t *Tenant) StageCategorizeRun(ctx context.Context, libraryID, jobID string, st CategorizeStage) (ProposalRun, int, error) {
	var runID string
	staged := 0
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		results, err := t.categorizeResults(ctx, q, jobID)
		if err != nil {
			return err
		}
		results = slices.DeleteFunc(results, func(r CategorizeResult) bool { return r.LibraryID != libraryID })
		now := t.s.nowMillis()
		for _, r := range results {
			items, found := st.Groups[r.GroupKey]
			if !found {
				continue
			}
			group, err := json.Marshal(nonNilIDs(items))
			if err != nil {
				return fmt.Errorf("encode categorize verdict items: %w", err)
			}
			if err := q.SaveCategorizeVerdict(ctx, db.SaveCategorizeVerdictParams{
				GroupKey: r.GroupKey, Outcome: r.Outcome, ItemIds: string(group), Now: now, LibraryID: libraryID, UserID: t.userID,
			}); err != nil {
				return fmt.Errorf("save categorize verdict: %w", err)
			}
		}
		results = slices.DeleteFunc(results, func(r CategorizeResult) bool { return r.Outcome != CategorizeKept })
		for _, r := range st.Pick(results) {
			if r.ProposalID != "" {
				if err := t.addToStagedProposal(ctx, q, libraryID, r.ProposalID, r.ItemIDs, now); err != nil {
					return err
				}
				continue
			}
			if runID == "" {
				runID = t.s.newID()
				n, err := q.CreateProposalRun(ctx, db.CreateProposalRunParams{
					ID: runID, Source: "auto", Now: now, JobRunID: nullString(jobID), LibraryID: libraryID, UserID: t.userID,
				})
				if err := rowsOrNotFound("create proposal run", n, err); err != nil {
					return err
				}
			}
			id := t.s.newID()
			var n int64
			if r.OutputID != "" {
				n, err = q.CreateAddProposal(ctx, db.CreateAddProposalParams{
					ID: id, Title: r.Title, Explanation: r.Reason, Now: now,
					RunID: runID, UserID: t.userID, OutputID: r.OutputID,
				})
				if err == nil && n == 0 {
					continue // The collection was deleted since the run read it.
				}
			} else {
				n, err = q.CreateProposal(ctx, db.CreateProposalParams{
					ID: id, Type: r.Type, Title: r.Title, Explanation: r.Reason, Target: "collection",
					Now: now, RunID: runID, UserID: t.userID,
				})
			}
			if err := rowsOrNotFound("create proposal", n, err); err != nil {
				return err
			}
			if err := t.insertProposalItems(ctx, q, id, r.ItemIDs); err != nil {
				return err
			}
			staged++
		}
		if err := q.DeleteCategorizeResults(ctx, db.DeleteCategorizeResultsParams{LibraryID: libraryID, UserID: t.userID}); err != nil {
			return fmt.Errorf("clear categorize results: %w", err)
		}
		return nil
	})
	if err != nil || runID == "" {
		return ProposalRun{}, 0, err
	}
	run, err := t.ProposalRun(ctx, runID)
	return run, staged, err
}

// addToStagedProposal puts the items a collection proposal of the library
// lacks at its end, if the proposal is still in review. Otherwise it does
// nothing.
func (t *Tenant) addToStagedProposal(ctx context.Context, q *db.Queries, libraryID, proposalID string, itemIDs []string, now int64) error {
	n, err := q.TouchStagedCollectionProposal(ctx, db.TouchStagedCollectionProposalParams{
		Now: now, ID: proposalID, UserID: t.userID, LibraryID: libraryID,
	})
	if err != nil {
		return fmt.Errorf("add to proposal: %w", err)
	}
	if n == 0 {
		return nil
	}
	have, err := q.ListItemIDsOfProposal(ctx, db.ListItemIDsOfProposalParams{ProposalID: proposalID, UserID: t.userID})
	if err != nil {
		return fmt.Errorf("list proposal items: %w", err)
	}
	for _, itemID := range itemIDs {
		if slices.Contains(have, itemID) {
			continue
		}
		n, err := q.InsertProposalItem(ctx, db.InsertProposalItemParams{
			Position: int64(len(have)), ProposalID: proposalID, UserID: t.userID, ItemID: itemID,
		})
		if err := rowsOrNotFound("add proposal item", n, err); err != nil {
			return err
		}
		have = append(have, itemID)
	}
	return nil
}

// LibraryProposalItems lists every proposal of a library, in any state,
// with its type and items.
func (t *Tenant) LibraryProposalItems(ctx context.Context, libraryID string) ([]ProposalItems, error) {
	rows, err := t.s.q.ListLibraryProposalItems(ctx, db.ListLibraryProposalItemsParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list library proposal items: %w", err)
	}
	var out []ProposalItems
	for _, r := range rows {
		if len(out) == 0 || out[len(out)-1].ID != r.ID {
			out = append(out, ProposalItems{ID: r.ID, Type: r.Type, Title: r.Title, State: r.State, Target: r.Target})
		}
		last := &out[len(out)-1]
		last.ItemIDs = append(last.ItemIDs, r.ItemID)
	}
	return out, nil
}

func nonNilIDs(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}

// CategorizeSummary is what a background job last counted of a library's
// categorization, from one value of its inputs count.
type CategorizeSummary struct {
	// Stale is true when what the candidate engine reads changed since the
	// summary was counted, or there is none yet.
	Stale bool
	// Unjudged counts the groups found that no run has judged, or that
	// gained an item since. JudgedBefore counts the verdicts remembered.
	Unjudged, JudgedBefore int
	// Next holds the first unjudged groups, encoded by the caller.
	Next []byte
	// ComputedAt is when it was counted; zero when there is none.
	ComputedAt time.Time
}

// CategorizeInputs returns how many times what the candidate engine reads
// of the library changed: its sync, its proposals and their items, its
// remembered verdicts and its managed outputs. Triggers count it (migration
// 0047). A foreign library is ErrNotFound.
func (t *Tenant) CategorizeInputs(ctx context.Context, libraryID string) (int64, error) {
	n, err := t.s.q.GetCategorizeInputs(ctx, db.GetCategorizeInputsParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return 0, notFound("library", err)
	}
	return n, nil
}

// CategorizeSummary returns the library's saved summary, stale when its
// inputs changed since. A library with none gives a stale zero summary. A
// foreign library is ErrNotFound.
func (t *Tenant) CategorizeSummary(ctx context.Context, libraryID string) (CategorizeSummary, error) {
	r, err := t.s.q.GetCategorizeSummary(ctx, db.GetCategorizeSummaryParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return CategorizeSummary{}, notFound("library", err)
	}
	if r.Found == 0 {
		return CategorizeSummary{Stale: true}, nil
	}
	return CategorizeSummary{
		Stale: r.Inputs != r.CurrentInputs, Unjudged: int(r.Unjudged), JudgedBefore: int(r.JudgedBefore),
		Next: []byte(r.NextGroups), ComputedAt: fromMillis(r.ComputedAt),
	}, nil
}

// SaveCategorizeSummary saves the library's summary as counted from inputs,
// the CategorizeInputs value read before counting began. A foreign library
// is ErrNotFound.
func (t *Tenant) SaveCategorizeSummary(ctx context.Context, libraryID string, inputs int64, s CategorizeSummary) error {
	n, err := t.s.q.SaveCategorizeSummary(ctx, db.SaveCategorizeSummaryParams{
		Inputs: inputs, Unjudged: int64(s.Unjudged), JudgedBefore: int64(s.JudgedBefore), NextGroups: string(s.Next),
		Now: t.s.nowMillis(), LibraryID: libraryID, UserID: t.userID,
	})
	return rowsOrNotFound("save categorize summary", n, err)
}
