// Package errcode gives an error a machine-readable code beside its message
// for people. The API's problem details and the job records carry the error
// as "<code>: <message>", and the web app matches on the code.
package errcode

import "errors"

// The codes the web app matches on.
const (
	// ServerOwnerRequired means Plex does not report the user as the
	// server owner, so they cannot manage its collections.
	ServerOwnerRequired = "server_owner_required"
	// LibraryDisabled means an admin turned the library off.
	LibraryDisabled = "library_disabled"
	// SetupAddressRequired means a first sign-in came from a public name
	// before Mithrandir was set up.
	SetupAddressRequired = "setup_address_required"
	// DemoMode means the public demo refused a change it keeps the same
	// for everyone; the web app explains it in a pop-up.
	DemoMode = "demo_mode"
)

// Error is an error with a code. Compare it with errors.Is against the
// value New returned, as with any sentinel error.
type Error struct {
	Code    string
	Message string
}

// New returns an error with code and message.
func New(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Error returns "<code>: <message>".
func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Message returns what to show a person for err: the message of the first
// Error in its chain, without the code, or else err's text.
func Message(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Message
	}
	return err.Error()
}
