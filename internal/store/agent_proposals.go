package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// StageAgentProposal stages a proposal an agent token's MCP client drafted,
// in one transaction: a run in the library, named for the token (agent),
// holding one staged proposal made from np, whose RunID is ignored. If the
// library already has a staged proposal that np repeats (one adding to the
// same collection, or a new one of the same target and title, ignoring
// case), it stages nothing and returns that one with created false, so a
// client that retries does not fill Review with copies. It returns
// ErrUnknownItem if an item is not in the library, and ErrUnknownOutput if
// np.OutputID is set and is not a live managed collection of the library.
func (t *Tenant) StageAgentProposal(ctx context.Context, libraryID, agent string, np NewProposal) (p Proposal, created bool, err error) {
	var proposalID string
	err = t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		found, err := q.FindStagedProposal(ctx, db.FindStagedProposalParams{
			UserID: t.userID, LibraryID: libraryID, OutputID: np.OutputID, Target: np.Target, Title: np.Title,
		})
		if err == nil {
			proposalID = found
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find staged proposal: %w", err)
		}
		runID, now := t.s.newID(), t.s.nowMillis()
		n, err := q.CreateAgentProposalRun(ctx, db.CreateAgentProposalRunParams{
			ID: runID, Agent: agent, Now: now, LibraryID: libraryID, UserID: t.userID,
		})
		if err := rowsOrNotFound("create proposal run", n, err); err != nil {
			return err
		}
		proposalID, err = t.stageInRun(ctx, q, runID, now, np)
		created = err == nil
		return err
	})
	if err != nil {
		return Proposal{}, false, err
	}
	p, err = t.Proposal(ctx, proposalID)
	return p, created, err
}
