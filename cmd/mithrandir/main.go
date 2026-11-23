// Command mithrandir is the Mithrandir server binary.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/SilmarilSoftware/mithrandir/internal/app"
	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/version"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run is the testable entry point. It serves until ctx is done and returns
// the process exit code.
func run(ctx context.Context, args []string, lookupEnv func(string) (string, bool), stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("mithrandir", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print the version and exit")
	demoMode := flags.Bool("demo", false, "run against bundled fake Plex and model servers; needs no config")
	configPath := flags.String("config", "mithrandir.yaml", "config file; a missing file means defaults plus MITHRANDIR_* variables")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	if *showVersion {
		_, _ = fmt.Fprintln(stdout, version.String())
		return 0
	}

	if *demoMode {
		next := lookupEnv
		lookupEnv = func(k string) (string, bool) {
			if k == "MITHRANDIR_DEMO" {
				return "true", true
			}
			return next(k)
		}
	}
	cfg, err := config.Load(*configPath, lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mithrandir: invalid configuration:\n%v\n", err)
		return 1
	}
	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	if err := app.Run(ctx, cfg, app.Options{Logger: logger}); err != nil {
		logger.Error("mithrandir stopped", "err", err)
		return 1
	}
	return 0
}
