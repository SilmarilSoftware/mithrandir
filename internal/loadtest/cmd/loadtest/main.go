// Command loadtest runs the load test (internal/loadtest) at one or more
// library sizes and writes a Markdown report and the raw numbers as JSON.
// `make loadtest` runs it; it is a manual step, never part of required CI
// (docs/testing.md, "Load test").
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/loadtest"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(1)
	}
}

// size is one library to test: movies and shows.
type size struct{ movies, shows int }

// parseSizes reads sizes such as "5000,50000,200000" or "20000+3000": a
// number of movies, optionally plus a number of shows.
func parseSizes(s string) ([]size, error) {
	var out []size
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(strings.ToLower(part))
		if part == "" {
			continue
		}
		movies, shows, _ := strings.Cut(part, "+")
		var sz size
		var err error
		if sz.movies, err = number(movies); err != nil {
			return nil, err
		}
		if shows != "" {
			if sz.shows, err = number(shows); err != nil {
				return nil, err
			}
		}
		out = append(out, sz)
	}
	if len(out) == 0 {
		return nil, errors.New("no sizes")
	}
	return out, nil
}

// number reads 5000, 5k or 1m.
func number(s string) (int, error) {
	mult := 1
	switch {
	case strings.HasSuffix(s, "k"):
		mult, s = 1000, strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		mult, s = 1_000_000, strings.TrimSuffix(s, "m")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("size %q: want a number such as 5000 or 5k", s)
	}
	return n * mult, nil
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("loadtest", flag.ContinueOnError)
	sizes := flags.String("sizes", "5k", "comma-separated library sizes: movies, or movies+shows, such as 5k,50k,20k+3k")
	binary := flags.String("binary", "bin/mithrandir", "the mithrandir binary to test (make build)")
	embed := flags.String("embed", loadtest.EmbedFake, "index with fake (fakellm vectors: pipeline and database only) or builtin (the real model)")
	modelDir := flags.String("model-dir", "models/granite-embedding-small-english-r2", "the builtin model's files (make model)")
	sample := flags.Int("embed-sample", 1000, "documents to embed in-process with the builtin model to measure its speed; 0 skips")
	idle := flags.Duration("idle", 15*time.Second, "how long to probe the app once indexing is done")
	out := flags.String("out", "", "directory for report.md and report.json; default bin/loadtest/<time>")
	seed := flags.Uint64("seed", 1, "seed of the generated library")
	noProbes := flags.Bool("no-probes", false, "run the phases without API probes, to time the work alone")
	keep := flags.Bool("keep", false, "keep each run's database (its directory is printed)")
	users := flags.Int("users", 1, "2 adds a second user of the same Plex server, who syncs and indexes after the first")
	jobs := flags.Int("jobs", loadtest.DefaultJobHistory, "finished jobs already in the job history when the phases start, as on an instance in use for months")
	if err := flags.Parse(args); err != nil {
		return err
	}
	szs, err := parseSizes(*sizes)
	if err != nil {
		return err
	}
	if *users != 1 && *users != 2 {
		return errors.New("-users: want 1 or 2")
	}
	if *embed != loadtest.EmbedFake && *embed != loadtest.EmbedBuiltin {
		return fmt.Errorf("-embed: want %s or %s", loadtest.EmbedFake, loadtest.EmbedBuiltin)
	}
	if *out == "" {
		*out = filepath.Join("bin", "loadtest", time.Now().UTC().Format("20060102-150405"))
	}
	if err := os.MkdirAll(*out, 0o750); err != nil {
		return err
	}
	var reps []*loadtest.Report
	var runErr error
	for _, sz := range szs {
		dir, err := os.MkdirTemp("", "mithrandir-loadtest-")
		if err != nil {
			return err
		}
		appLog, err := os.Create(filepath.Join(*out, fmt.Sprintf("app-%d-%d.log", sz.movies, sz.shows)))
		if err != nil {
			return err
		}
		rep, err := loadtest.Run(ctx, loadtest.Options{
			Binary: *binary, Movies: sz.movies, Shows: sz.shows, Seed: *seed, Embed: *embed,
			ModelDir: *modelDir, EmbedSample: *sample, Idle: *idle, Dir: dir, Log: stdout, AppLog: appLog, NoProbes: *noProbes,
			SecondUser: *users == 2, JobHistory: *jobs,
		})
		_ = appLog.Close()
		if *keep {
			_, _ = fmt.Fprintf(stdout, "kept the database in %s\n", dir)
		} else {
			_ = os.RemoveAll(dir)
		}
		if rep != nil {
			if b := rep.Builtin; b != nil && b.DocsPerSecond > 0 {
				b.ProjectedMovies = time.Duration(float64(rep.Movies) / b.DocsPerSecond * float64(time.Second))
				b.ProjectedEpisodes = time.Duration(float64(rep.Episodes) / b.DocsPerSecond * float64(time.Second))
			}
			reps = append(reps, rep)
		}
		if err != nil {
			runErr = fmt.Errorf("%d movies + %d shows: %w", sz.movies, sz.shows, err)
			break
		}
	}
	if err := write(*out, reps); err != nil {
		return errors.Join(runErr, err)
	}
	_, _ = fmt.Fprintf(stdout, "report: %s\n", filepath.Join(*out, "report.md"))
	return runErr
}

func write(dir string, reps []*loadtest.Report) error {
	md, err := os.Create(filepath.Join(dir, "report.md")) //nolint:gosec // G304: the report directory is the operator's own flag
	if err != nil {
		return err
	}
	loadtest.Markdown(md, reps)
	if err := md.Close(); err != nil {
		return err
	}
	js, err := json.MarshalIndent(reps, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "report.json"), js, 0o600)
}
