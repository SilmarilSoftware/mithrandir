package chat

import (
	"context"
	"errors"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
)

// ModelError is a failed model call in a turn. Its message is what every
// member sees, so it gives a short reason and never the host's own error
// text, which can carry the provider's internal URL. Detail is the full
// text, for the admin's turn debug view.
type ModelError struct {
	What string
	Err  error
}

func (e *ModelError) Error() string { return e.What + ": " + modelReason(e.Err) }

func (e *ModelError) Unwrap() error { return e.Err }

// Detail is the error with the host's full text.
func (e *ModelError) Detail() string { return e.What + ": " + e.Err.Error() }

// modelReason says why a model call failed in words safe for any member.
func modelReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "it took too long"
	case errors.Is(err, ai.ErrTokenCap):
		return "the provider's monthly token cap is reached"
	case errors.Is(err, ai.ErrSettingsFixed):
		return ai.ErrSettingsFixed.Error()
	case errors.Is(err, ai.ErrInvalidOutput):
		return "its reply did not match the expected format"
	}
	return "the model's host returned an error; an admin can see it in the turn's debug view"
}

// errorDetail is err's text for the debug view: a ModelError's full detail.
func errorDetail(err error) string {
	if me := (*ModelError)(nil); errors.As(err, &me) {
		return me.Detail()
	}
	return err.Error()
}
