// Package outputs writes approved proposals to Plex and keeps track of what
// it wrote. Applying is a background job and the only code path that
// creates collections in Plex. It follows claim-then-apply: the job claims
// the proposal (approved -> applying), writes once, records the durable
// remote result (apply_pending), then records the managed output (applied).
// A retry resumes from the recorded state and never writes a second time.
// An apply whose result is not known is left apply_uncertain and settled by
// a reconcile job, which only reads Plex.
package outputs

import (
	"context"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// ApplyJobType is the job type of an apply. Its payload is the proposal ID.
const ApplyJobType = "output.apply"

var (
	// ErrServerOwnerRequired means Plex does not currently report the user
	// as the server owner, so they cannot write its collections.
	ErrServerOwnerRequired = errors.New("server_owner_required: Plex does not report you as the server owner")
	// ErrNotApproved means only an approved proposal can be applied.
	ErrNotApproved = errors.New("only an approved proposal can be applied")
	// ErrUnsupportedTarget means the proposal's target cannot be applied yet.
	// v1 applies collections; playlists come later.
	ErrUnsupportedTarget = errors.New("only collection proposals can be applied")
	// ErrNoItems means none of the proposal's items are still in the library.
	ErrNoItems = errors.New("none of the proposal's items are in the library")
	// ErrUncertain means a write to Plex may or may not have happened. The
	// proposal is left apply_uncertain instead of trying again.
	ErrUncertain = errors.New("the result of the Plex write is not known")
)

// Entitler returns a user's connection if their access to its server is
// fresh, checking again with Plex if needed. connections.Service is one.
type Entitler interface {
	Entitled(ctx context.Context, tn *store.Tenant, connectionID string) (store.PlexConnection, error)
}

// Service queues applies and runs them as jobs.
type Service struct {
	Store       *store.Store
	Sealer      *seal.Sealer
	Connections Entitler
	// NewPMS returns a client for one server endpoint. It must also be a
	// plex.CollectionWriter. Outside tests it dials through the SSRF guard.
	NewPMS func(baseURL, token string) (plex.PMS, error)
	// Wake, if set, tells the job runner a job was queued.
	Wake func()
}

// StartApply queues the apply of one of the user's approved collection
// proposals. If an apply of it is already queued or running, it returns
// that run and started is false. The caller has checked that the user may
// see the proposal; the job checks ownership again before it writes.
func (s *Service) StartApply(ctx context.Context, tn *store.Tenant, proposalID string) (run store.JobRun, started bool, err error) {
	pr, err := tn.Proposal(ctx, proposalID)
	if err != nil {
		return store.JobRun{}, false, err
	}
	if pr.Target != string(proposals.TargetCollection) {
		return store.JobRun{}, false, ErrUnsupportedTarget
	}
	if active, err := tn.ActiveJobRun(ctx, ApplyJobType, []byte(proposalID)); err == nil {
		return active, false, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.JobRun{}, false, err
	}
	if pr.State != string(proposals.Approved) {
		return store.JobRun{}, false, ErrNotApproved
	}
	run, started, err = tn.EnqueueJobOnce(ctx, ApplyJobType, []byte(proposalID))
	if err != nil {
		return store.JobRun{}, false, fmt.Errorf("start apply: %w", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// Apply is the job handler for ApplyJobType.
func (s *Service) Apply(ctx context.Context, j *jobs.Job) error {
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("apply owner", err)
	}
	pr, err := tn.Proposal(ctx, string(j.Payload))
	if err != nil {
		return permanentIfNotFound("apply proposal", err)
	}
	if pr.Target != string(proposals.TargetCollection) {
		return jobs.Permanent(ErrUnsupportedTarget)
	}
	switch proposals.State(pr.State) {
	case proposals.Applied:
		return nil
	case proposals.ApplyPending:
		// The write and its result are recorded; only the output is left.
		return finish(ctx, tn, pr.ID)
	case proposals.Applying:
		// An earlier attempt claimed it and never recorded a result: Plex may
		// have the collection already, so writing again could duplicate it.
		return s.uncertain(ctx, tn, pr.ID, errors.New("an earlier attempt stopped mid-apply"))
	case proposals.Approved:
	default:
		return jobs.Permanent(fmt.Errorf("%w: it is %s", ErrNotApproved, pr.State))
	}
	return s.claimAndWrite(ctx, tn, pr)
}

func (s *Service) claimAndWrite(ctx context.Context, tn *store.Tenant, pr store.Proposal) error {
	lib, conn, pms, err := s.client(ctx, tn, pr)
	if err != nil {
		return err
	}
	if conn.Role != store.PlexRoleOwner {
		return jobs.Permanent(ErrServerOwnerRequired)
	}
	keys, err := tn.ProposalRatingKeys(ctx, pr.ID)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return jobs.Permanent(ErrNoItems)
	}
	writer, ok := pms.(plex.CollectionWriter)
	if !ok {
		return jobs.Permanent(errors.New("plex client cannot write collections"))
	}

	// Claim: from here on a retry must not write again.
	if err := tn.SetProposalState(ctx, pr.ID, string(proposals.Approved), string(proposals.Applying)); err != nil {
		return jobs.Permanent(fmt.Errorf("claim proposal: %w", err))
	}
	col, err := writer.CreateCollection(ctx, lib.SectionKey, pr.Title, keys)
	if err != nil {
		// The request may have reached Plex even though no answer came back.
		return s.uncertain(ctx, tn, pr.ID, err)
	}
	if err := tn.RecordApplyResult(ctx, pr.ID, col.RatingKey); err != nil {
		// Still applying with no result: a retry marks it uncertain.
		return fmt.Errorf("record apply result: %w", err)
	}
	return finish(ctx, tn, pr.ID)
}

// client returns the library a proposal's run belongs to, the user's
// connection to its server with freshly checked access, and a Plex client
// for that server.
func (s *Service) client(ctx context.Context, tn *store.Tenant, pr store.Proposal) (store.Library, store.PlexConnection, plex.PMS, error) {
	run, err := tn.ProposalRun(ctx, pr.RunID)
	if err != nil {
		return store.Library{}, store.PlexConnection{}, nil, permanentIfNotFound("proposal run", err)
	}
	return s.libraryClient(ctx, tn, run.LibraryID)
}

// libraryClient is client for a library.
func (s *Service) libraryClient(ctx context.Context, tn *store.Tenant, libraryID string) (store.Library, store.PlexConnection, plex.PMS, error) {
	fail := func(err error) (store.Library, store.PlexConnection, plex.PMS, error) {
		return store.Library{}, store.PlexConnection{}, nil, err
	}
	lib, err := tn.Library(ctx, libraryID)
	if err != nil {
		return fail(permanentIfNotFound("library", err))
	}
	conn, err := s.Connections.Entitled(ctx, tn, lib.ConnectionID)
	switch {
	case errors.Is(err, connections.ErrCheckFailed):
		return fail(err) // Plex may answer on the next attempt.
	case err != nil:
		return fail(jobs.Permanent(fmt.Errorf("check plex access: %w", err)))
	}
	token, err := s.Sealer.Open(conn.ServerTokenSealed, connections.ServerTokenAD(conn.ID))
	if err != nil {
		return fail(jobs.Permanent(fmt.Errorf("open server token: %w", err)))
	}
	pms, err := s.NewPMS(conn.BaseURL, string(token))
	if err != nil {
		return fail(jobs.Permanent(fmt.Errorf("plex client: %w", err)))
	}
	return lib, conn, pms, nil
}

func finish(ctx context.Context, tn *store.Tenant, proposalID string) error {
	if err := tn.FinishApply(ctx, proposalID); err != nil {
		return fmt.Errorf("finish apply: %w", err)
	}
	return nil
}

// uncertain moves a claimed proposal to apply_uncertain and fails the job
// for good. It runs even if ctx was cancelled, so a lost answer still
// leaves the proposal in a state that says so.
func (s *Service) uncertain(ctx context.Context, tn *store.Tenant, proposalID string, cause error) error {
	ctx = context.WithoutCancel(ctx)
	err := tn.SetProposalState(ctx, proposalID, string(proposals.Applying), string(proposals.ApplyUncertain))
	if err != nil {
		return fmt.Errorf("%w: %w; mark apply uncertain: %w", ErrUncertain, cause, err)
	}
	// If queueing fails, the next startup queues the reconcile instead.
	if err := s.queueReconcile(ctx, tn, proposalID); err != nil {
		return jobs.Permanent(fmt.Errorf("%w: %w; %w", ErrUncertain, cause, err))
	}
	return jobs.Permanent(fmt.Errorf("%w: %w", ErrUncertain, cause))
}

func permanentIfNotFound(what string, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return jobs.Permanent(fmt.Errorf("%s: %w", what, err))
	}
	return err
}
