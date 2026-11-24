package outputs

import (
	"context"
	"fmt"
	"slices"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// ReconcileJobType is the job type that settles an apply_uncertain
// proposal. Its payload is the proposal ID.
const ReconcileJobType = "output.reconcile"

// RecoverApplies runs at startup, before the job runner starts. Any claim
// still applying was cut off mid-apply, so it becomes apply_uncertain. Then
// every apply_uncertain proposal gets a reconcile queued, unless one is
// already queued. It returns how many proposals it queued or found queued.
func (s *Service) RecoverApplies(ctx context.Context) (int, error) {
	refs, err := s.Store.AbandonApplyClaims(ctx)
	if err != nil {
		return 0, err
	}
	for _, ref := range refs {
		tn, err := s.Store.Tenant(ctx, ref.UserID)
		if err != nil {
			return 0, fmt.Errorf("recover applies: %w", err)
		}
		if err := s.queueReconcile(ctx, tn, ref.ProposalID); err != nil {
			return 0, err
		}
	}
	return len(refs), nil
}

func (s *Service) queueReconcile(ctx context.Context, tn *store.Tenant, proposalID string) error {
	_, started, err := tn.EnqueueJobOnce(ctx, ReconcileJobType, []byte(proposalID))
	if err != nil {
		return fmt.Errorf("queue reconcile: %w", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return nil
}

// Reconcile is the job handler for ReconcileJobType. It looks in the
// proposal's library for a collection with the proposal's title and exactly
// its items. If Plex has one, the apply did happen: the proposal records it
// and becomes applied. If not, the proposal goes back to approved so it can
// be applied again. It never writes to Plex. If Plex cannot be read, the job
// retries and the proposal stays apply_uncertain.
func (s *Service) Reconcile(ctx context.Context, j *jobs.Job) error {
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("reconcile owner", err)
	}
	pr, err := tn.Proposal(ctx, string(j.Payload))
	if err != nil {
		return permanentIfNotFound("reconcile proposal", err)
	}
	if pr.State != string(proposals.ApplyUncertain) {
		return nil // Already settled.
	}
	if pr.Target != string(proposals.TargetCollection) {
		return jobs.Permanent(ErrUnsupportedTarget)
	}
	lib, _, pms, err := s.client(ctx, tn, pr)
	if err != nil {
		return err
	}
	keys, err := tn.ProposalRatingKeys(ctx, pr.ID)
	if err != nil {
		return err
	}
	ratingKey, found, err := findCollection(ctx, pms, lib.SectionKey, pr.Title, keys)
	if err != nil {
		return fmt.Errorf("look for the collection in plex: %w", err)
	}
	if !found {
		if err := tn.SetProposalState(ctx, pr.ID, string(proposals.ApplyUncertain), string(proposals.Approved)); err != nil {
			return jobs.Permanent(fmt.Errorf("return proposal to approved: %w", err))
		}
		return nil
	}
	if err := tn.RecordReconciledResult(ctx, pr.ID, ratingKey); err != nil {
		return jobs.Permanent(fmt.Errorf("record reconciled result: %w", err))
	}
	return finish(ctx, tn, pr.ID)
}

// findCollection returns the rating key of the section's collection titled
// title whose items are exactly keys, in any order.
func findCollection(ctx context.Context, pms plex.PMS, sectionKey, title string, keys []string) (string, bool, error) {
	cols, err := pms.Collections(ctx, sectionKey)
	if err != nil {
		return "", false, err
	}
	want := slices.Sorted(slices.Values(keys))
	for _, c := range cols {
		if c.Title != title || c.ChildCount != len(want) {
			continue
		}
		items, err := pms.CollectionItems(ctx, c.RatingKey)
		if err != nil {
			return "", false, err
		}
		got := make([]string, 0, len(items))
		for _, m := range items {
			got = append(got, m.RatingKey)
		}
		slices.Sort(got)
		if slices.Equal(got, want) {
			return c.RatingKey, true, nil
		}
	}
	return "", false, nil
}
