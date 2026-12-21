package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

var (
	// ErrStateChanged means a proposal is no longer in the state the caller
	// expected, because another request moved it first.
	ErrStateChanged = errors.New("proposal state changed")
	// ErrNotEditable means a proposal's items cannot change in its state.
	ErrNotEditable = errors.New("proposal items cannot be edited in this state")
	// ErrUnknownItem means an edit named an item that is not in the
	// proposal run's library.
	ErrUnknownItem = errors.New("item is not in the proposal's library")
	// ErrUnknownOutput means a proposal to add to a managed collection named
	// one that is not a live managed collection of the run's library.
	ErrUnknownOutput = errors.New("collection is not a managed collection of the proposal's library")
)

// ProposalRun is one batch of proposals for a library, from auto-categorization
// or chat.
type ProposalRun struct {
	ID, LibraryID, Source string
	// Agent names the agent token whose MCP client staged the run's
	// proposal (StageAgentProposal); it is empty otherwise.
	Agent                string
	CreatedAt, UpdatedAt time.Time
}

// NewProposal is a proposal to stage in a run. Its items are library item IDs
// of the run's library, in order.
type NewProposal struct {
	RunID, Type, Title, Explanation, Target string
	ItemIDs                                 []string
	// OutputID, read only by StageChatDraft, makes it a proposal to add the
	// items to that managed collection: its type and target are then
	// plex_collection and collection, whatever Type and Target say.
	OutputID string
}

// Proposal is a stored proposal. The proposals package owns the lifecycle
// rules for State.
type Proposal struct {
	ID, RunID, Type, Title, Explanation, Target, State string
	// OutputID is the managed collection an add proposal adds its items
	// to, or empty for a proposal that creates a new output.
	OutputID             string
	ItemIDs              []string
	CreatedAt, UpdatedAt time.Time
}

// CreateProposalRun starts a run of the given source in one of the user's
// libraries, drafted by the categorize model the job run of ctx last called
// (WithJobRun), or the categorize role's model when it called none. A chat
// run starts when a draft is staged (StageChatDraft) and keeps the draft's.
func (t *Tenant) CreateProposalRun(ctx context.Context, libraryID, source string) (ProposalRun, error) {
	id := t.s.newID()
	n, err := t.s.q.CreateProposalRun(ctx, db.CreateProposalRunParams{
		ID: id, Source: source, Now: t.s.nowMillis(), JobRunID: nullString(JobRunID(ctx)), LibraryID: libraryID, UserID: t.userID,
	})
	if err := rowsOrNotFound("create proposal run", n, err); err != nil {
		return ProposalRun{}, err
	}
	return t.ProposalRun(ctx, id)
}

// ProposalRun returns one of the user's runs.
func (t *Tenant) ProposalRun(ctx context.Context, id string) (ProposalRun, error) {
	row, err := t.s.q.GetProposalRun(ctx, db.GetProposalRunParams{ID: id, UserID: t.userID})
	if err != nil {
		return ProposalRun{}, notFound("proposal run", err)
	}
	return proposalRunFromRow(row), nil
}

// ProposalRuns lists a library's runs, newest first. A foreign library has
// none.
func (t *Tenant) ProposalRuns(ctx context.Context, libraryID string) ([]ProposalRun, error) {
	rows, err := t.s.q.ListProposalRuns(ctx, db.ListProposalRunsParams{LibraryID: libraryID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list proposal runs: %w", err)
	}
	out := make([]ProposalRun, 0, len(rows))
	for _, r := range rows {
		out = append(out, proposalRunFromRow(r))
	}
	return out, nil
}

// CreateProposal stages a proposal with its items in one transaction. Every
// item must belong to the run's library.
func (t *Tenant) CreateProposal(ctx context.Context, np NewProposal) (Proposal, error) {
	id := t.s.newID()
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.CreateProposal(ctx, db.CreateProposalParams{
			ID: id, Type: np.Type, Title: np.Title, Explanation: np.Explanation, Target: np.Target,
			Now: t.s.nowMillis(), RunID: np.RunID, UserID: t.userID,
		})
		if err := rowsOrNotFound("create proposal", n, err); err != nil {
			return err
		}
		return t.insertProposalItems(ctx, q, id, np.ItemIDs)
	})
	if err != nil {
		return Proposal{}, err
	}
	return t.Proposal(ctx, id)
}

// Proposal returns one of the user's proposals with its item IDs.
func (t *Tenant) Proposal(ctx context.Context, id string) (Proposal, error) {
	row, err := t.s.q.GetProposal(ctx, db.GetProposalParams{ID: id, UserID: t.userID})
	if err != nil {
		return Proposal{}, notFound("proposal", err)
	}
	items, err := t.s.q.ListItemIDsOfProposal(ctx, db.ListItemIDsOfProposalParams{ProposalID: id, UserID: t.userID})
	if err != nil {
		return Proposal{}, fmt.Errorf("list proposal items: %w", err)
	}
	p := proposalFromRow(row)
	p.ItemIDs = items
	return p, nil
}

// Proposals lists a run's proposals, oldest first, with their item IDs. A
// foreign run has none.
func (t *Tenant) Proposals(ctx context.Context, runID string) ([]Proposal, error) {
	rows, err := t.s.q.ListProposals(ctx, db.ListProposalsParams{RunID: runID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list proposals: %w", err)
	}
	items, err := t.s.q.ListProposalItemIDs(ctx, db.ListProposalItemIDsParams{RunID: runID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list proposal items: %w", err)
	}
	byProposal := make(map[string][]string)
	for _, it := range items {
		byProposal[it.ProposalID] = append(byProposal[it.ProposalID], it.ItemID)
	}
	out := make([]Proposal, 0, len(rows))
	for _, r := range rows {
		p := proposalFromRow(r)
		p.ItemIDs = byProposal[p.ID]
		out = append(out, p)
	}
	return out, nil
}

// SetProposalState moves a proposal from one state to another, only if it is
// still in from; otherwise it returns ErrStateChanged. The caller checks the
// move against the lifecycle in the proposals package first.
func (t *Tenant) SetProposalState(ctx context.Context, id, from, to string) error {
	n, err := t.s.q.SetProposalState(ctx, db.SetProposalStateParams{
		ToState: to, Now: t.s.nowMillis(), ID: id, UserID: t.userID, FromState: from,
	})
	if err != nil {
		return fmt.Errorf("set proposal state: %w", err)
	}
	if n == 0 {
		if _, err := t.Proposal(ctx, id); err != nil {
			return err
		}
		return ErrStateChanged
	}
	return nil
}

// DeleteRejectedProposal deletes one of the user's proposals with its items,
// only while it is rejected; otherwise it returns ErrStateChanged. Chat
// drafts staged as it lose the link and are marked as having had their
// proposal deleted.
func (t *Tenant) DeleteRejectedProposal(ctx context.Context, id string) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if _, err := q.GetProposal(ctx, db.GetProposalParams{ID: id, UserID: t.userID}); err != nil {
			return notFound("proposal", err)
		}
		return t.deleteRejected(ctx, q, id)
	})
}

// DeleteRejectedProposals deletes the rejected proposals the user's list
// across libraries shows, narrowed to one library and one target when they
// are not empty, and returns how many it deleted.
func (t *Tenant) DeleteRejectedProposals(ctx context.Context, libraryID, target string) (int, error) {
	var n int
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		ids, err := q.ListRejectedProposalIDs(ctx, db.ListRejectedProposalIDsParams{
			UserID: t.userID, LibraryID: libraryID, Target: target,
		})
		if err != nil {
			return fmt.Errorf("list rejected proposals: %w", err)
		}
		for _, id := range ids {
			if err := t.deleteRejected(ctx, q, id); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

func (t *Tenant) deleteRejected(ctx context.Context, q *db.Queries, id string) error {
	if err := q.UnlinkDeletedProposalDrafts(ctx, db.UnlinkDeletedProposalDraftsParams{
		Now: sql.NullInt64{Int64: t.s.nowMillis(), Valid: true}, ProposalID: nullString(id), UserID: t.userID,
	}); err != nil {
		return fmt.Errorf("unlink chat drafts: %w", err)
	}
	n, err := q.DeleteRejectedProposal(ctx, db.DeleteRejectedProposalParams{ID: id, UserID: t.userID})
	if err != nil {
		return fmt.Errorf("delete proposal: %w", err)
	}
	if n == 0 {
		return ErrStateChanged
	}
	return nil
}

// SetProposalItems replaces a proposal's items, in order, in one transaction.
// It returns ErrNotEditable unless the proposal is staged or approved, and
// ErrNotFound if any item is not in the run's library.
func (t *Tenant) SetProposalItems(ctx context.Context, id string, itemIDs []string) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.TouchEditableProposal(ctx, db.TouchEditableProposalParams{Now: t.s.nowMillis(), ID: id, UserID: t.userID})
		if err != nil {
			return fmt.Errorf("edit proposal: %w", err)
		}
		if n == 0 {
			if _, err := q.GetProposal(ctx, db.GetProposalParams{ID: id, UserID: t.userID}); err != nil {
				return notFound("proposal", err)
			}
			return ErrNotEditable
		}
		if err := q.DeleteProposalItems(ctx, db.DeleteProposalItemsParams{ProposalID: id, UserID: t.userID}); err != nil {
			return fmt.Errorf("clear proposal items: %w", err)
		}
		return t.insertProposalItems(ctx, q, id, itemIDs)
	})
}

func (t *Tenant) insertProposalItems(ctx context.Context, q *db.Queries, proposalID string, itemIDs []string) error {
	for i, itemID := range itemIDs {
		n, err := q.InsertProposalItem(ctx, db.InsertProposalItemParams{
			Position: int64(i), ProposalID: proposalID, UserID: t.userID, ItemID: itemID,
		})
		if err := rowsOrNotFound("save proposal item", n, err); err != nil {
			return err
		}
	}
	return nil
}

func proposalRunFromRow(r db.ProposalRun) ProposalRun {
	return ProposalRun{
		ID: r.ID, LibraryID: r.LibraryID, Source: r.Source, Agent: r.Agent,
		CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
}

func proposalFromRow(r db.Proposal) Proposal {
	return Proposal{
		ID: r.ID, RunID: r.RunID, Type: r.Type, Title: r.Title, Explanation: r.Explanation,
		Target: r.Target, State: r.State, OutputID: r.OutputID.String,
		CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
}

// ProposalFilter narrows LibraryProposals. Empty fields match every value.
type ProposalFilter struct {
	State, Target, RunID string
	Offset, Limit        int
}

// ProposalSummary is a proposal in a list: no item IDs, only their count,
// its run's source and agent (see ProposalRun), and its first few items
// for a poster stack.
type ProposalSummary struct {
	Proposal
	Source    string
	Agent     string
	ItemCount int64
	Posters   []ProposalPoster
	// OutputTitle names the managed collection an addition adds to, while
	// Mithrandir manages it; it is empty otherwise.
	OutputTitle string
}

// ProposalPoster is one of the first items of a proposal, for its poster
// stack in a list.
type ProposalPoster struct {
	ID, Title string
}

// postersPerProposal is how many items LibraryProposals returns per
// proposal for its poster stack.
const postersPerProposal = 4

// LibraryProposals lists a library's proposals, newest first. A foreign
// library has none.
func (t *Tenant) LibraryProposals(ctx context.Context, libraryID string, f ProposalFilter) ([]ProposalSummary, error) {
	rows, err := t.s.q.ListLibraryProposals(ctx, db.ListLibraryProposalsParams{
		LibraryID: libraryID, UserID: t.userID, State: f.State, Target: f.Target, RunID: f.RunID,
		Off: int64(f.Offset), Lim: int64(f.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list library proposals: %w", err)
	}
	posters := map[string][]ProposalPoster{}
	if len(rows) > 0 {
		prow, err := t.s.q.ListLibraryProposalPosters(ctx, db.ListLibraryProposalPostersParams{
			LibraryID: libraryID, UserID: t.userID, Per: postersPerProposal,
		})
		if err != nil {
			return nil, fmt.Errorf("list proposal posters: %w", err)
		}
		for _, r := range prow {
			posters[r.ProposalID] = append(posters[r.ProposalID], ProposalPoster{ID: r.ID, Title: r.Title})
		}
	}
	out := make([]ProposalSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, ProposalSummary{
			Source: r.Source, Agent: r.Agent, ItemCount: r.ItemCount, Posters: posters[r.ID], OutputTitle: r.OutputTitle,
			Proposal: proposalFromRow(db.Proposal{
				ID: r.ID, UserID: r.UserID, RunID: r.RunID, Type: r.Type, Title: r.Title, Explanation: r.Explanation,
				Target: r.Target, State: r.State, OutputID: r.OutputID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			}),
		})
	}
	return out, nil
}

// LibraryProposal is a proposal in a list across libraries: a summary with
// its library.
type LibraryProposal struct {
	ProposalSummary
	LibraryID, LibraryTitle, LibraryMediaType string
}

// AllProposals lists the proposals of every live library, newest first, or
// of libraryID alone when it is not empty. A collection proposal is listed
// only on a server Plex last reported the user owns, as Home counts them.
// A foreign library has none.
func (t *Tenant) AllProposals(ctx context.Context, libraryID string, f ProposalFilter) ([]LibraryProposal, error) {
	rows, err := t.s.q.ListTenantProposals(ctx, db.ListTenantProposalsParams{
		UserID: t.userID, LibraryID: libraryID, State: f.State, Target: f.Target, RunID: f.RunID,
		Off: int64(f.Offset), Lim: int64(f.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list proposals: %w", err)
	}
	posters := map[string][]ProposalPoster{}
	if len(rows) > 0 {
		ids := make([]string, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		prow, err := t.s.q.ListProposalPosters(ctx, db.ListProposalPostersParams{
			Ids: ids, UserID: t.userID, Per: postersPerProposal,
		})
		if err != nil {
			return nil, fmt.Errorf("list proposal posters: %w", err)
		}
		for _, r := range prow {
			posters[r.ProposalID] = append(posters[r.ProposalID], ProposalPoster{ID: r.ID, Title: r.Title})
		}
	}
	out := make([]LibraryProposal, 0, len(rows))
	for _, r := range rows {
		out = append(out, LibraryProposal{
			LibraryID: r.LibraryID, LibraryTitle: r.LibraryTitle, LibraryMediaType: r.LibraryMediaType,
			ProposalSummary: ProposalSummary{
				Source: r.Source, Agent: r.Agent, ItemCount: r.ItemCount, Posters: posters[r.ID], OutputTitle: r.OutputTitle,
				Proposal: proposalFromRow(db.Proposal{
					ID: r.ID, UserID: r.UserID, RunID: r.RunID, Type: r.Type, Title: r.Title, Explanation: r.Explanation,
					Target: r.Target, State: r.State, OutputID: r.OutputID, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
				}),
			},
		})
	}
	return out, nil
}

// ProposalItem is an item of a proposal, for review.
type ProposalItem struct {
	ID, Title string
	Year      int
}

// ProposalItems returns a proposal's items in order. A foreign proposal has
// none.
func (t *Tenant) ProposalItems(ctx context.Context, proposalID string) ([]ProposalItem, error) {
	rows, err := t.s.q.ListProposalItemSummaries(ctx, db.ListProposalItemSummariesParams{ProposalID: proposalID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list proposal items: %w", err)
	}
	out := make([]ProposalItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, ProposalItem{ID: r.ID, Title: r.Title, Year: int(r.Year)})
	}
	return out, nil
}

// CollectionOverlap is an existing Plex collection that holds some of a
// proposal's items.
type CollectionOverlap struct {
	Title     string
	ItemCount int
}

// ProposalCollections says how a proposal's items sit in existing Plex
// collections: how many of them are in at least one, and which collections
// hold them, most items first. The collection the proposal's own apply
// created is left out.
type ProposalCollections struct {
	InCollection int
	Collections  []CollectionOverlap
}

// ProposalPlexCollections returns how a proposal's items sit in the
// library's Plex collections, as of the last sync. A foreign proposal has
// none.
func (t *Tenant) ProposalPlexCollections(ctx context.Context, proposalID string) (ProposalCollections, error) {
	rows, err := t.s.q.ListProposalItemPlexCollections(ctx, db.ListProposalItemPlexCollectionsParams{ProposalID: proposalID, UserID: t.userID})
	if err != nil {
		return ProposalCollections{}, fmt.Errorf("list proposal plex collections: %w", err)
	}
	return collectionOverlaps(rows), nil
}

// collectionOverlaps counts, from (item, collection) pairs, the distinct
// items in any collection and the items in each collection.
func collectionOverlaps(rows []db.ListProposalItemPlexCollectionsRow) ProposalCollections {
	items := map[string]bool{}
	index := map[string]int{}
	out := ProposalCollections{Collections: []CollectionOverlap{}}
	for _, r := range rows {
		items[r.ItemID] = true
		i, ok := index[r.CollectionID]
		if !ok {
			i = len(out.Collections)
			index[r.CollectionID] = i
			out.Collections = append(out.Collections, CollectionOverlap{Title: r.Title})
		}
		out.Collections[i].ItemCount++
	}
	out.InCollection = len(items)
	slices.SortStableFunc(out.Collections, func(a, b CollectionOverlap) int {
		if a.ItemCount != b.ItemCount {
			return b.ItemCount - a.ItemCount
		}
		return strings.Compare(a.Title, b.Title)
	})
	return out
}

// ProposalEdit changes a proposal under review. A nil field stays as it is.
type ProposalEdit struct {
	Title, Explanation *string
	ItemIDs            []string
}

// EditProposal renames a proposal, changes its explanation and replaces its
// items, in one
// transaction. Like SetProposalItems, it returns ErrNotEditable unless the
// proposal is staged or approved, and ErrUnknownItem if an item is not in
// the run's library.
func (t *Tenant) EditProposal(ctx context.Context, id string, e ProposalEdit) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		var n int64
		var err error
		if e.Title != nil || e.Explanation != nil {
			n, err = q.SetEditableProposalText(ctx, db.SetEditableProposalTextParams{
				Title: optString(e.Title), Explanation: optString(e.Explanation), Now: t.s.nowMillis(), ID: id, UserID: t.userID,
			})
		} else {
			n, err = q.TouchEditableProposal(ctx, db.TouchEditableProposalParams{Now: t.s.nowMillis(), ID: id, UserID: t.userID})
		}
		if err != nil {
			return fmt.Errorf("edit proposal: %w", err)
		}
		if n == 0 {
			if _, err := q.GetProposal(ctx, db.GetProposalParams{ID: id, UserID: t.userID}); err != nil {
				return notFound("proposal", err)
			}
			return ErrNotEditable
		}
		if e.ItemIDs == nil {
			return nil
		}
		if err := q.DeleteProposalItems(ctx, db.DeleteProposalItemsParams{ProposalID: id, UserID: t.userID}); err != nil {
			return fmt.Errorf("clear proposal items: %w", err)
		}
		if err := t.insertProposalItems(ctx, q, id, e.ItemIDs); errors.Is(err, ErrNotFound) {
			return ErrUnknownItem
		} else if err != nil {
			return err
		}
		return nil
	})
}

// optString is a NULL for a nil pointer, so an optional edit keeps the
// stored value; an empty string is a value.
func optString(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *s, Valid: true}
}
