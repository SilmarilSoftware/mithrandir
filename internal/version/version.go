// Package version reports the build version of Mithrandir.
package version

import "fmt"

// These are set at build time with -ldflags.
var (
	Version = "dev"
	Commit  = "none"
)

// String returns the version line printed by `mithrandir --version`.
func String() string {
	return fmt.Sprintf("mithrandir %s (%s)", Version, Commit)
}
