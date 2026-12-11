package errcode_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/errcode"
)

func TestErrorKeepsItsCodeInItsText(t *testing.T) {
	err := errcode.New(errcode.ServerOwnerRequired, "Plex does not report you as the server owner")
	if got, want := err.Error(), "server_owner_required: Plex does not report you as the server owner"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(fmt.Errorf("apply: %w", err), err) {
		t.Fatal("a wrapped Error does not match its sentinel")
	}
}

func TestMessage(t *testing.T) {
	coded := errcode.New(errcode.LibraryDisabled, "this library is turned off")
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"coded", coded, "this library is turned off"},
		{"wrapped", fmt.Errorf("categorize: %w", coded), "this library is turned off"},
		{"plain", errors.New("no model is picked"), "no model is picked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := errcode.Message(tt.err); got != tt.want {
				t.Fatalf("Message() = %q, want %q", got, tt.want)
			}
		})
	}
}
