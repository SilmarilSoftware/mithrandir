// Package proposals holds the proposal model shared by auto-categorization
// and chat: types, targets and the lifecycle state machine.
package proposals

import (
	"errors"
	"fmt"
)

// State is where a proposal is in its lifecycle.
type State string

// The lifecycle states. Staged, approved and rejected move freely among
// themselves. Apply runs approved -> applying -> apply_pending -> applied, or
// applying -> apply_uncertain when the remote result is not known. A
// reconcile then moves apply_uncertain to apply_pending if Plex has the
// output, or back to approved if it does not.
const (
	Staged         State = "staged"
	Approved       State = "approved"
	Rejected       State = "rejected"
	Applying       State = "applying"
	ApplyPending   State = "apply_pending"
	Applied        State = "applied"
	ApplyUncertain State = "apply_uncertain"
)

// States lists every state.
var States = []State{Staged, Approved, Rejected, Applying, ApplyPending, Applied, ApplyUncertain}

// ErrTransition means a state change the lifecycle does not allow.
var ErrTransition = errors.New("proposal state change not allowed")

// transitions maps each state to the states it may move to.
var transitions = map[State][]State{
	Staged:       {Approved, Rejected},
	Approved:     {Staged, Rejected, Applying},
	Rejected:     {Staged, Approved},
	Applying:     {ApplyPending, ApplyUncertain},
	ApplyPending: {Applied},
	// Only the reconcile job makes these moves; see CanReview.
	ApplyUncertain: {ApplyPending, Approved},
}

// CanTransition reports whether a proposal in from may move to to.
func CanTransition(from, to State) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Transition returns to if the lifecycle allows from -> to, or an error
// wrapping ErrTransition.
func Transition(from, to State) (State, error) {
	if !CanTransition(from, to) {
		return from, fmt.Errorf("%w: %s -> %s", ErrTransition, from, to)
	}
	return to, nil
}

// CanReview reports whether a person may approve, reject or re-stage a
// proposal in state s. The apply states belong to the apply and reconcile
// jobs.
func CanReview(s State) bool { return s == Staged || s == Approved || s == Rejected }

// CanEditItems reports whether a proposal's items may change in state s.
func CanEditItems(s State) bool { return s == Staged || s == Approved }

// Target is where an applied proposal goes in Plex.
type Target string

// The targets: a library-wide collection (server owners) or a personal
// playlist (shared users).
const (
	TargetCollection Target = "collection"
	TargetPlaylist   Target = "playlist"
)

// Source is what produced a proposal run.
type Source string

// The run sources.
const (
	SourceAuto Source = "auto"
	SourceChat Source = "chat"
)

// Type is the kind of grouping a proposal makes.
type Type string

// The proposal types, shared by auto-categorization and chat.
const (
	TypeSeries         Type = "series"
	TypeUniverse       Type = "universe"
	TypeActor          Type = "actor"
	TypeDirector       Type = "director"
	TypeGenre          Type = "genre"
	TypeDecade         Type = "decade"
	TypeYear           Type = "year"
	TypeStudio         Type = "studio"
	TypeLabel          Type = "label"
	TypePlexCollection Type = "plex_collection"
)

// Types lists every proposal type.
var Types = []Type{
	TypeSeries, TypeUniverse, TypeActor, TypeDirector, TypeGenre, TypeDecade, TypeYear, TypeStudio, TypeLabel, TypePlexCollection,
}
