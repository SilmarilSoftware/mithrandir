package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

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
// model's reason, or why the group was skipped. GroupItemIDs are the items
// the group had when it was judged: they are saved as its verdict and not
// read back with the result.
type CategorizeResult struct {
	JobID, GroupKey, LibraryID string
	Position                   int
	Outcome                    string
	Type, Title, Reason        string
	ItemIDs                    []string
	GroupItemIDs               []string
}

// ProposalItems is a proposal's type and items.
type ProposalItems struct {
	ID, Type string
	ItemIDs  []string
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

// SaveCategorizeResult records one judged group, and remembers its verdict
// with the items the group had. A group the job already saved keeps its
// first result. A foreign library is ErrNotFound.
func (t *Tenant) SaveCategorizeResult(ctx context.Context, r CategorizeResult) error {
	items, err := json.Marshal(nonNilIDs(r.ItemIDs))
	if err != nil {
		return fmt.Errorf("encode categorize result items: %w", err)
	}
	group, err := json.Marshal(nonNilIDs(r.GroupItemIDs))
	if err != nil {
		return fmt.Errorf("encode categorize verdict items: %w", err)
	}
	now := t.s.nowMillis()
	saved := false
	err = t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.SaveCategorizeResult(ctx, db.SaveCategorizeResultParams{
			JobID: r.JobID, GroupKey: r.GroupKey, Position: int64(r.Position), Outcome: r.Outcome,
			Type: r.Type, Title: r.Title, Reason: r.Reason, ItemIds: string(items), Now: now,
			LibraryID: r.LibraryID, UserID: t.userID,
		})
		if err != nil || n == 0 {
			return err
		}
		saved = true
		return q.SaveCategorizeVerdict(ctx, db.SaveCategorizeVerdictParams{
			GroupKey: r.GroupKey, Outcome: r.Outcome, ItemIds: string(group), Now: now,
			LibraryID: r.LibraryID, UserID: t.userID,
		})
	})
	if err != nil {
		return fmt.Errorf("save categorize result: %w", err)
	}
	if !saved {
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

// StageCategorizeRun turns the job's kept results into one auto proposal run
// of collection proposals and deletes the library's results, all in one
// transaction. check sees the kept results first, in judging order, and
// returns the ones to stage, in the order to stage them. It may change their
// items. With nothing staged it creates no run and returns a zero
// ProposalRun.
func (t *Tenant) StageCategorizeRun(ctx context.Context, libraryID, jobID string, check func([]CategorizeResult) []CategorizeResult) (ProposalRun, int, error) {
	var runID string
	staged := 0
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		results, err := t.categorizeResults(ctx, q, jobID)
		if err != nil {
			return err
		}
		results = slices.DeleteFunc(results, func(r CategorizeResult) bool {
			return r.Outcome != CategorizeKept || r.LibraryID != libraryID
		})
		now := t.s.nowMillis()
		for _, r := range check(results) {
			if runID == "" {
				runID = t.s.newID()
				n, err := q.CreateProposalRun(ctx, db.CreateProposalRunParams{
					ID: runID, Source: "auto", Now: now, LibraryID: libraryID, UserID: t.userID,
				})
				if err := rowsOrNotFound("create proposal run", n, err); err != nil {
					return err
				}
			}
			id := t.s.newID()
			n, err := q.CreateProposal(ctx, db.CreateProposalParams{
				ID: id, Type: r.Type, Title: r.Title, Explanation: r.Reason, Target: "collection",
				Now: now, RunID: runID, UserID: t.userID,
			})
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
			out = append(out, ProposalItems{ID: r.ID, Type: r.Type})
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
