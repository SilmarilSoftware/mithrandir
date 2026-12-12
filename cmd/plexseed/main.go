// Command plexseed makes the real-Plex test server match the seed manifest
// (docs/testing.md, "Real Plex"). It creates the
// sections the server lacks, scans any section missing a manifest title, and
// waits until every section holds its titles. It changes nothing on a server
// that already matches and never deletes a section or an item. It deletes
// only collections and playlists named mithrandir-test-* that are more than
// a day old, which crashed write tests left behind.
//
// The owner's plex.tv token comes from PLEX_TEST_OWNER_TOKEN, never a flag,
// so it stays out of process lists. Every token is redacted from the log.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/plex"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stderr)
	stop()
	os.Exit(code)
}

// run is the testable entry point and returns the process exit code.
func run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	flags := flag.NewFlagSet("plexseed", flag.ContinueOnError)
	flags.SetOutput(stderr)
	manifestPath := flags.String("manifest", "testdata/plex-seed/manifest.json", "seed manifest")
	serverURL := flags.String("server", getenv("PLEX_TEST_URL"), "the test server's URL (default $PLEX_TEST_URL)")
	tvURL := flags.String("plex-tv", "https://plex.tv", "plex.tv base URL")
	timeout := flags.Duration("timeout", 10*time.Minute, "how long to wait for scans")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	token := getenv("PLEX_TEST_OWNER_TOKEN")
	if token == "" || *serverURL == "" {
		_, _ = fmt.Fprintln(stderr, "plexseed: set PLEX_TEST_OWNER_TOKEN and -server (or PLEX_TEST_URL)")
		return 2
	}
	r := &redactor{}
	r.add(token)
	log := slog.New(slog.NewTextHandler(redactWriter{w: stderr, r: r}, nil))

	m, err := loadManifest(*manifestPath)
	if err != nil {
		log.Error("plexseed failed", "err", err)
		return 1
	}
	id := plex.Identity{ClientIdentifier: "mithrandir-plexseed", Product: "Mithrandir plexseed", Version: "1", Platform: "Linux", Device: "CI"}
	tv, err := plex.NewTVClient(*tvURL, id, nil)
	if err != nil {
		log.Error("plexseed failed", "err", err)
		return 1
	}
	s := &seeder{
		manifest: m, tv: tv, serverURL: *serverURL, token: token, id: id,
		// The operator picks -server, not Plex, so the guard for
		// Plex-advertised addresses does not apply; it would refuse the test
		// server's private Railway address, which the harness seeds through.
		// connect checks the server's identity before anything else, and the
		// client never follows a redirect, so the token goes nowhere else.
		hc: &http.Client{
			Timeout:       time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		clock: realClock{}, log: log, redact: r,
		timeout: *timeout, poll: 5 * time.Second,
	}
	if err := s.run(ctx); err != nil {
		log.Error("plexseed failed", "err", err)
		return 1
	}
	return 0
}
