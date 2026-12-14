package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// AddProposalWaiting reports whether a proposal to add the item to one of
// the user's outputs is waiting for review (staged or approved).
func (t *Tenant) AddProposalWaiting(ctx context.Context, outputID, itemID string) (bool, error) {
	n, err := t.s.q.CountWaitingAddProposals(ctx, db.CountWaitingAddProposalsParams{
		UserID: t.userID, OutputID: nullString(outputID), ItemID: itemID,
	})
	if err != nil {
		return false, fmt.Errorf("count waiting add proposals: %w", err)
	}
	return n > 0, nil
}

// StageAddProposal stages, in one of the user's runs, a proposal to add the
// item to a managed collection of the run's library, in one transaction. A
// playlist, a deleted output, an output of another library and an item
// outside the library are ErrNotFound.
func (t *Tenant) StageAddProposal(ctx context.Context, runID, outputID, itemID, title, explanation string) (Proposal, error) {
	id := t.s.newID()
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.CreateAddProposal(ctx, db.CreateAddProposalParams{
			ID: id, Title: title, Explanation: explanation, Now: t.s.nowMillis(),
			RunID: runID, UserID: t.userID, OutputID: outputID,
		})
		if err := rowsOrNotFound("stage add proposal", n, err); err != nil {
			return err
		}
		return t.insertProposalItems(ctx, q, id, []string{itemID})
	})
	if err != nil {
		return Proposal{}, err
	}
	return t.Proposal(ctx, id)
}

// FinishAddProposal records an approved add proposal as applied once its
// items are in Plex, in one transaction: its live items join the end of
// its output's recorded items (those recorded already stay where they are),
// the films it added are recorded as activity and the output is stamped as
// written now. A proposal that is no longer
// approved is ErrStateChanged.
func (t *Tenant) FinishAddProposal(ctx context.Context, proposalID string) error {
	pr, err := t.Proposal(ctx, proposalID)
	if err != nil {
		return err
	}
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if err := setState(ctx, q, t, proposalID, "approved", "applied"); err != nil {
			return err
		}
		err := t.recordFilms(ctx, q, pr.OutputID, change{kind: ActivityAdded}, func() error {
			err := q.AppendManagedOutputProposalItems(ctx, db.AppendManagedOutputProposalItemsParams{ProposalID: proposalID, UserID: t.userID})
			if err != nil {
				return fmt.Errorf("record added items: %w", err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		n, err := q.MarkManagedOutputWritten(ctx, db.MarkManagedOutputWrittenParams{Now: t.nullNow(), ID: pr.OutputID, UserID: t.userID})
		return rowsOrNotFound("mark managed output written", n, err)
	})
}

// AutoAddition is a film a collection's auto-apply rule added.
type AutoAddition struct {
	ID, OutputID, OutputTitle, LibraryID, ItemID, ItemTitle string
	ItemYear                                                int
	CreatedAt                                               time.Time
}

// RecordAutoAddition records that the auto-apply rule of one of the user's
// outputs added a live item of its library to it in Plex, in one
// transaction: the item joins the end of the output's recorded items
// (unless it is recorded already), the output is stamped as written now,
// the addition is saved on behalf of whoever turned the rule on, and it is
// recorded as activity. It returns the addition. A foreign output or item is ErrNotFound.
func (t *Tenant) RecordAutoAddition(ctx context.Context, outputID, itemID string) (AutoAddition, error) {
	id := t.s.newID()
	err := t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if _, err := q.AppendManagedOutputItem(ctx, db.AppendManagedOutputItemParams{OutputID: outputID, UserID: t.userID, ItemID: itemID}); err != nil {
			return fmt.Errorf("record added item: %w", err)
		}
		n, err := q.MarkManagedOutputWritten(ctx, db.MarkManagedOutputWrittenParams{Now: t.nullNow(), ID: outputID, UserID: t.userID})
		if err := rowsOrNotFound("mark managed output written", n, err); err != nil {
			return err
		}
		n, err = q.InsertAutoAddition(ctx, db.InsertAutoAdditionParams{
			ID: id, ItemID: itemID, Now: t.s.nowMillis(), OutputID: outputID, UserID: t.userID,
		})
		if err := rowsOrNotFound("record auto addition", n, err); err != nil {
			return err
		}
		films, err := outputFilms(ctx, q, t, outputID)
		if err != nil {
			return err
		}
		c := change{kind: ActivityAutoAdded, automatic: true, autoAdditionID: id}
		for _, f := range films {
			if f.ID == itemID {
				c.films.Added = []Film{{Title: f.Title, Year: int(f.Year)}}
			}
		}
		return t.record(ctx, q, outputID, c)
	})
	if err != nil {
		return AutoAddition{}, err
	}
	return t.AutoAddition(ctx, id)
}

// AutoAdditions lists the user's last limit additions that nobody undid,
// newest first, leaving out those of deleted outputs.
func (t *Tenant) AutoAdditions(ctx context.Context, limit int) ([]AutoAddition, error) {
	rows, err := t.s.q.ListAutoAdditions(ctx, db.ListAutoAdditionsParams{UserID: t.userID, Lim: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list auto additions: %w", err)
	}
	out := make([]AutoAddition, 0, len(rows))
	for _, r := range rows {
		out = append(out, AutoAddition{
			ID: r.ID, OutputID: r.OutputID, OutputTitle: r.OutputTitle, LibraryID: r.LibraryID,
			ItemID: r.ItemID, ItemTitle: r.ItemTitle, ItemYear: int(r.ItemYear), CreatedAt: fromMillis(r.CreatedAt),
		})
	}
	return out, nil
}

// AutoAddition returns one of the user's additions that nobody undid. An
// undone one, one of a deleted output and a foreign one are ErrNotFound.
func (t *Tenant) AutoAddition(ctx context.Context, id string) (AutoAddition, error) {
	r, err := t.s.q.GetAutoAddition(ctx, db.GetAutoAdditionParams{ID: id, UserID: t.userID})
	if err != nil {
		return AutoAddition{}, notFound("auto addition", err)
	}
	return AutoAddition{
		ID: r.ID, OutputID: r.OutputID, OutputTitle: r.OutputTitle, LibraryID: r.LibraryID,
		ItemID: r.ItemID, ItemTitle: r.ItemTitle, ItemYear: int(r.ItemYear), CreatedAt: fromMillis(r.CreatedAt),
	}, nil
}

// MarkAutoAdditionUndone records that the user undid one of their
// additions. An addition already undone, or a foreign one, is ErrNotFound.
func (t *Tenant) MarkAutoAdditionUndone(ctx context.Context, id string) error {
	n, err := t.s.q.MarkAutoAdditionUndone(ctx, db.MarkAutoAdditionUndoneParams{Now: t.nullNow(), ID: id, UserID: t.userID})
	return rowsOrNotFound("mark auto addition undone", n, err)
}
