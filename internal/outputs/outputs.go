// Package outputs writes approved proposals to Plex and keeps track of what
// it wrote. Applying is a background job and the only code path that
// creates collections and playlists in Plex. A collection needs Plex to
// report the user as the server owner; a playlist is made with the user's
// own server token, so it is theirs alone. It follows claim-then-apply: the job claims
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
	"log/slog"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/errcode"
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
	ErrServerOwnerRequired = errcode.New(errcode.ServerOwnerRequired, "Plex does not report you as the server owner")
	// ErrNotApproved means only an approved proposal can be applied.
	ErrNotApproved = errors.New("only an approved proposal can be applied")
	// ErrUnsupportedTarget means the proposal's target is neither a
	// collection nor a playlist, so it cannot be applied.
	ErrUnsupportedTarget = errors.New("only collection and playlist proposals can be applied")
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
	// plex.CollectionWriter and a plex.UserPlaylists. Outside tests it dials through the SSRF guard.
	NewPMS func(baseURL, token string) (plex.PMS, error)
	// Wake, if set, tells the job runner a job was queued.
	Wake func()
	// Model returns the categorize role's model, for the new-media step. It
	// returns store.ErrNotFound when no model is picked; nil means none.
	Model func(ctx context.Context) (ai.Model, error)
	// Publish, if set, sends a live event to one user's event streams.
	Publish func(userID string, ev any)
	// Logger, if set, reports steps the new-media step skipped.
	Logger *slog.Logger

	// writes is held by whatever works on an output; see turn.
	writes turn
}

// Applicable reports whether a proposal with this target can be applied.
func Applicable(target string) bool {
	return target == string(proposals.TargetCollection) || target == string(proposals.TargetPlaylist)
}

// StartApply queues the apply of one of the user's approved proposals. If an apply of it is already queued or running, it returns
// that run and started is false. The caller has checked that the user may
// see the proposal; the job checks ownership again before it writes.
func (s *Service) StartApply(ctx context.Context, tn *store.Tenant, proposalID string) (run store.JobRun, started bool, err error) {
	pr, err := tn.Proposal(ctx, proposalID)
	if err != nil {
		return store.JobRun{}, false, err
	}
	if !Applicable(pr.Target) {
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
	release, err := s.writes.take(ctx)
	if err != nil {
		return err
	}
	defer release()
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("apply owner", err)
	}
	pr, err := tn.Proposal(ctx, string(j.Payload))
	if err != nil {
		return permanentIfNotFound("apply proposal", err)
	}
	if !Applicable(pr.Target) {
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
	if pr.OutputID != "" {
		return s.addToOutput(ctx, tn, pr)
	}
	return s.claimAndWrite(ctx, tn, pr)
}

// addToOutput applies an approved add proposal: it adds the proposal's
// films that the collection lacks in Plex, then records them as the
// collection's last items and the proposal as applied. Plex is read first,
// so a retry after a write whose answer was lost adds nothing twice; the
// proposal stays approved until then. While an update or delete of the
// collection is queued or running the job tries again later.
func (s *Service) addToOutput(ctx context.Context, tn *store.Tenant, pr store.Proposal) error {
	o, err := tn.ManagedOutput(ctx, pr.OutputID)
	if err != nil {
		return permanentIfNotFound("collection to add to", err)
	}
	if err := s.idle(ctx, tn, o.ID); err != nil {
		return err
	}
	_, conn, pms, err := s.libraryClient(ctx, tn, o.LibraryID)
	if err != nil {
		return err
	}
	w, err := s.writer(ctx, o, conn, pms)
	if err != nil {
		return err
	}
	keys, err := tn.ProposalRatingKeys(ctx, pr.ID)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return jobs.Permanent(ErrNoItems)
	}
	var adds []string
	for _, k := range keys {
		if !w.live[k] {
			adds = append(adds, k)
		}
	}
	if len(adds) > 0 {
		if err := w.add(ctx, adds); err != nil {
			return writeError(o, err)
		}
	}
	if err := tn.FinishAddProposal(ctx, pr.ID); err != nil {
		return jobs.Permanent(fmt.Errorf("record add proposal applied: %w", err))
	}
	return nil
}

func (s *Service) claimAndWrite(ctx context.Context, tn *store.Tenant, pr store.Proposal) error {
	lib, conn, pms, err := s.client(ctx, tn, pr)
	if err != nil {
		return err
	}
	create, err := creator(pr, lib, conn, pms)
	if err != nil {
		return err
	}
	keys, err := tn.ProposalRatingKeys(ctx, pr.ID)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return jobs.Permanent(ErrNoItems)
	}

	// Claim: from here on a retry must not write again.
	if err := tn.SetProposalState(ctx, pr.ID, string(proposals.Approved), string(proposals.Applying)); err != nil {
		return jobs.Permanent(fmt.Errorf("claim proposal: %w", err))
	}
	ratingKey, err := create(ctx, keys)
	if err != nil {
		// The request may have reached Plex even though no answer came back.
		return s.uncertain(ctx, tn, pr.ID, err)
	}
	if err := tn.RecordApplyResult(ctx, pr.ID, ratingKey); err != nil {
		// Still applying with no result: a retry marks it uncertain.
		return fmt.Errorf("record apply result: %w", err)
	}
	return finish(ctx, tn, pr.ID)
}

// createFunc makes a proposal's output in Plex with the given items and
// returns its rating key.
type createFunc func(ctx context.Context, ratingKeys []string) (string, error)

// creator checks that the user may write the proposal's target and returns
// the write that makes it. A collection needs Plex to report the user as
// the server owner. A playlist needs nothing more: pms holds the user's own
// server token, so Plex makes the playlist in their account.
func creator(pr store.Proposal, lib store.Library, conn store.PlexConnection, pms plex.PMS) (createFunc, error) {
	switch proposals.Target(pr.Target) {
	case proposals.TargetCollection:
		if conn.Role != store.PlexRoleOwner {
			return nil, jobs.Permanent(ErrServerOwnerRequired)
		}
		writer, ok := pms.(plex.CollectionWriter)
		if !ok {
			return nil, jobs.Permanent(errors.New("plex client cannot write collections"))
		}
		return func(ctx context.Context, keys []string) (string, error) {
			col, err := writer.CreateCollection(ctx, lib.SectionKey, pr.Title, keys)
			return col.RatingKey, err
		}, nil
	case proposals.TargetPlaylist:
		writer, ok := pms.(plex.UserPlaylists)
		if !ok {
			return nil, jobs.Permanent(errors.New("plex client cannot write playlists"))
		}
		return func(ctx context.Context, keys []string) (string, error) {
			pl, err := writer.CreatePlaylist(ctx, pr.Title, keys)
			return pl.RatingKey, err
		}, nil
	default:
		return nil, jobs.Permanent(ErrUnsupportedTarget)
	}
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
