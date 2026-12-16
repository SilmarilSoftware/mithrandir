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
	"strings"
	"syscall"

	"github.com/SilmarilSoftware/mithrandir/internal/app"
	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/version"
)

func main() {
	if code := startAsUser(os.LookupEnv, os.Getuid(), os.Getgid(), osUserSys(), os.Stderr); code != 0 {
		os.Exit(code)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr, app.Options{})
	stop()
	os.Exit(code)
}

// startAsUser applies PUID, PGID and UMASK before anything else runs, and
// returns a non-zero exit code when it cannot.
func startAsUser(lookupEnv func(string) (string, bool), uid, gid int, sys userSys, stderr io.Writer) int {
	p, err := planUser(lookupEnv, uid, gid)
	if err == nil {
		err = applyUser(p, sys, slog.New(slog.NewJSONHandler(stderr, nil)))
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mithrandir: %v\n", err)
		return 1
	}
	return 0
}

// run is the testable entry point. It serves until ctx is done and returns
// the process exit code. opts reach app.Run with the logger filled in.
func run(ctx context.Context, args []string, lookupEnv func(string) (string, bool), stdout, stderr io.Writer, opts app.Options) int {
	if givesConfigFlag(args) {
		_, _ = fmt.Fprintln(stderr, config.FileRemoved)
		return 2
	}
	flags := flag.NewFlagSet("mithrandir", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print the version and exit")
	demoMode := flags.Bool("demo", false, "run against bundled fake Plex and model servers")
	publicDemo := flags.Bool("public-demo", false, "run the demo for anyone to visit: no sign-in, no destructive changes, a fresh start every hour")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	if *showVersion {
		_, _ = fmt.Fprintln(stdout, version.String())
		return 0
	}

	for name, on := range map[string]bool{"MITHRANDIR_DEMO": *demoMode, "MITHRANDIR_PUBLIC_DEMO": *publicDemo} {
		if !on {
			continue
		}
		next := lookupEnv
		lookupEnv = func(k string) (string, bool) {
			if k == name {
				return "true", true
			}
			return next(k)
		}
	}
	cfg, err := config.Load(lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "mithrandir: invalid configuration:\n%v\n", err)
		return 1
	}
	logger := slog.New(slog.NewJSONHandler(stderr, nil))
	opts.Logger = logger
	if err := app.Run(ctx, cfg, opts); err != nil {
		logger.Error("mithrandir stopped", "err", err)
		return 1
	}
	return 0
}

// givesConfigFlag reports whether args pass the removed --config flag, in
// any of the forms the flag package accepts, before the first non-flag.
func givesConfigFlag(args []string) bool {
	for _, a := range args {
		if a == "--" || !strings.HasPrefix(a, "-") {
			return false
		}
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if name == "config" {
			return true
		}
	}
	return false
}
