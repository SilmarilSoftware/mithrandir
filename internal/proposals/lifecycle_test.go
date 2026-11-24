package proposals

import (
	"errors"
	"testing"
)

func TestTransitions(t *testing.T) {
	allowed := map[[2]State]bool{
		{Staged, Approved}:             true,
		{Staged, Rejected}:             true,
		{Approved, Staged}:             true,
		{Approved, Rejected}:           true,
		{Rejected, Staged}:             true,
		{Rejected, Approved}:           true,
		{Approved, Applying}:           true,
		{Applying, ApplyPending}:       true,
		{Applying, ApplyUncertain}:     true,
		{ApplyPending, Applied}:        true,
		{ApplyUncertain, ApplyPending}: true,
		{ApplyUncertain, Approved}:     true,
	}
	// Every pair of states, including a state to itself, is checked.
	for _, from := range States {
		for _, to := range States {
			want := allowed[[2]State{from, to}]
			t.Run(string(from)+"->"+string(to), func(t *testing.T) {
				if got := CanTransition(from, to); got != want {
					t.Fatalf("CanTransition = %v, want %v", got, want)
				}
				got, err := Transition(from, to)
				if want {
					if err != nil || got != to {
						t.Fatalf("Transition = %q, %v, want %q", got, err, to)
					}
					return
				}
				if !errors.Is(err, ErrTransition) || got != from {
					t.Fatalf("Transition = %q, %v, want %q and ErrTransition", got, err, from)
				}
			})
		}
	}
}

func TestUnknownStateCannotMove(t *testing.T) {
	if CanTransition("bogus", Staged) || CanTransition(Staged, "bogus") {
		t.Fatal("an unknown state moved")
	}
}

func TestCanEditItems(t *testing.T) {
	for _, s := range States {
		want := s == Staged || s == Approved
		if got := CanEditItems(s); got != want {
			t.Errorf("CanEditItems(%s) = %v, want %v", s, got, want)
		}
	}
}

func TestCanReview(t *testing.T) {
	for _, s := range States {
		want := s == Staged || s == Approved || s == Rejected
		if got := CanReview(s); got != want {
			t.Errorf("CanReview(%s) = %v, want %v", s, got, want)
		}
	}
}
