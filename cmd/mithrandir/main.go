// Command mithrandir is the Mithrandir server binary.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/SilmarilSoftware/mithrandir/internal/version"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is the testable entry point. It returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("mithrandir", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print the version and exit")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	if *showVersion {
		_, _ = fmt.Fprintln(stdout, version.String())
		return 0
	}

	_, _ = fmt.Fprintln(stderr, "mithrandir: the server is not implemented yet; see docs/spec.md")
	return 1
}
