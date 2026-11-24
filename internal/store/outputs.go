package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// ManagedOutput is a collection or playlist Mithrandir created in Plex from
// an applied proposal.
type ManagedOutput struct {
	ID, LibraryID, Kind, RatingKey, Title, LastProposalID string
	LastSyncedAt, CreatedAt, UpdatedAt                    time.Time
}

// ProposalRatingKeys returns the Plex rating keys of a proposal's live items,
// in order. Items a sync no longer saw are left out.
func (t *Tenant) ProposalRatingKeys(ctx context.Context, proposalID string) ([]string, error) {
	keys, err := t.s.q.ListProposalRatingKeys(ctx, db.ListProposalRatingKeysParams{ProposalID: proposalID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list proposal rating keys: %w", err)
	}
	return keys, nil
}

// RecordApplyResult saves the durable remote result of an apply, the rating
// key Plex gave the new output, and moves the proposal from applying to
// apply_pending, in one transaction. A proposal that is no longer applying
// is ErrStateChanged.
func (t *Tenant) RecordApplyResult(ctx context.Context, proposalID, ratingKey string) error {
	return t.recordResult(ctx, proposalID, ratingKey, "applying")
}

// RecordReconciledResult is RecordApplyResult for an apply_uncertain
// proposal whose output a reconcile found in Plex.
func (t *Tenant) RecordReconciledResult(ctx context.Context, proposalID, ratingKey string) error {
	return t.recordResult(ctx, proposalID, ratingKey, "apply_uncertain")
}

func (t *Tenant) recordResult(ctx context.Context, proposalID, ratingKey, from string) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.InsertApplyResult(ctx, db.InsertApplyResultParams{
			RatingKey: ratingKey, Now: t.s.nowMillis(), ProposalID: proposalID, UserID: t.userID, FromState: from,
		})
		if err != nil {
			return fmt.Errorf("record apply result: %w", err)
		}
		if n == 0 {
			return ErrStateChanged
		}
		return setState(ctx, q, t, proposalID, from, "apply_pending")
	})
}

// ProposalRef names one user's proposal.
type ProposalRef struct{ UserID, ProposalID string }

// AbandonApplyClaims moves every proposal left applying to apply_uncertain
// and returns every apply_uncertain proposal, in one transaction. It spans
// all users, so call it only at startup, before the job runner starts.
func (s *Store) AbandonApplyClaims(ctx context.Context) ([]ProposalRef, error) {
	var refs []ProposalRef
	err := s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		if err := q.AbandonApplyClaims(ctx, s.nowMillis()); err != nil {
			return fmt.Errorf("abandon apply claims: %w", err)
		}
		rows, err := q.ListUncertainProposals(ctx)
		if err != nil {
			return fmt.Errorf("list uncertain proposals: %w", err)
		}
		for _, r := range rows {
			refs = append(refs, ProposalRef{UserID: r.UserID, ProposalID: r.ID})
		}
		return nil
	})
	return refs, err
}

// ApplyResult returns the rating key recorded for a proposal's apply, or
// ErrNotFound if none was recorded.
func (t *Tenant) ApplyResult(ctx context.Context, proposalID string) (string, error) {
	row, err := t.s.q.GetApplyResult(ctx, db.GetApplyResultParams{ProposalID: proposalID, UserID: t.userID})
	if err != nil {
		return "", notFound("apply result", err)
	}
	return row.RatingKey, nil
}

// FinishApply records the managed output of an apply_pending proposal from
// its recorded result and moves the proposal to applied, in one transaction.
// A proposal that is no longer apply_pending is ErrStateChanged.
func (t *Tenant) FinishApply(ctx context.Context, proposalID string) error {
	id := t.s.newID()
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.InsertManagedOutput(ctx, db.InsertManagedOutputParams{
			ID: id, Now: t.nullNow(), ProposalID: proposalID, UserID: t.userID,
		})
		if err != nil {
			return fmt.Errorf("record managed output: %w", err)
		}
		if n == 0 {
			return ErrStateChanged
		}
		return setState(ctx, q, t, proposalID, "apply_pending", "applied")
	})
}

// ManagedOutputs lists the user's managed outputs, oldest first.
func (t *Tenant) ManagedOutputs(ctx context.Context) ([]ManagedOutput, error) {
	rows, err := t.s.q.ListManagedOutputs(ctx, t.userID)
	if err != nil {
		return nil, fmt.Errorf("list managed outputs: %w", err)
	}
	out := make([]ManagedOutput, 0, len(rows))
	for _, r := range rows {
		o := ManagedOutput{
			ID: r.ID, LibraryID: r.LibraryID, Kind: r.Kind, RatingKey: r.RatingKey, Title: r.Title,
			LastProposalID: r.LastProposalID.String,
			CreatedAt:      fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
		}
		if r.LastSyncedAt.Valid {
			o.LastSyncedAt = fromMillis(r.LastSyncedAt.Int64)
		}
		out = append(out, o)
	}
	return out, nil
}

// setState is SetProposalState inside a transaction.
func setState(ctx context.Context, q *db.Queries, t *Tenant, id, from, to string) error {
	n, err := q.SetProposalState(ctx, db.SetProposalStateParams{
		ToState: to, Now: t.s.nowMillis(), ID: id, UserID: t.userID, FromState: from,
	})
	if err != nil {
		return fmt.Errorf("set proposal state: %w", err)
	}
	if n == 0 {
		return ErrStateChanged
	}
	return nil
}
