package config

import (
	"fmt"
	"log/slog"
)

const redacted = "[redacted]"

// Secret is a string that redacts itself wherever it is printed, logged or
// encoded. Call Reveal to get the value.
type Secret string

// Reveal returns the secret value. Use it only where the value is consumed.
func (s Secret) Reveal() string { return string(s) }

// String returns a placeholder, never the value.
func (s Secret) String() string { return redacted }

// GoString returns a placeholder for %#v.
func (s Secret) GoString() string { return redacted }

// Format prints a placeholder for every fmt verb, including %x and %q.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redacted)) }

// LogValue keeps the value out of slog output.
func (s Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText keeps the value out of JSON and other text encodings.
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
