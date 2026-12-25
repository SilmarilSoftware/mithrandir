// Command perfcheck compares a load test's report.json with the earlier
// runs kept in a history directory, saves it there, drops runs older than
// the keep window, and exits 1 when a phase or a probe's p95 has been slower
// than the trend allows for several runs in a row. railway-test-harness.yml runs it on the nightly perf suite's report
// (docs/testing.md, "Real Plex and the test harness").
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/loadtest"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "perfcheck:", err)
		os.Exit(1)
	}
}

// errSlower means the run was measured and saved, and something regressed.
var errSlower = errors.New("slower than the trend; see the table above")

func run(args []string, stdout io.Writer, now time.Time) error {
	flags := flag.NewFlagSet("perfcheck", flag.ContinueOnError)
	report := flags.String("report", "", "the load test's report.json")
	history := flags.String("history", "", "directory that keeps earlier runs' reports")
	keep := flags.Duration("keep", 30*24*time.Hour, "how long a run stays in the history")
	trend := loadtest.Trend{}
	// Chosen by replaying two weeks of real nights (docs/testing.md).
	flags.IntVar(&trend.Window, "window", 14, "how many earlier runs make the median")
	flags.IntVar(&trend.MinRuns, "min-runs", 5, "runs a metric needs in its median before it can regress")
	flags.IntVar(&trend.Nights, "nights", 3, "runs in a row that must be slower for a metric to regress")
	flags.IntVar(&trend.MinSamples, "min-samples", 20, "samples a probe's p95 needs to count")
	flags.Float64Var(&trend.Worse, "worse", 0.15, "fraction over the median that counts as slower")
	flags.DurationVar(&trend.Phase, "phase-floor", 5*time.Second, "least a phase must slow down by to count")
	flags.DurationVar(&trend.Probe, "probe-floor", 200*time.Millisecond, "least a probe's p95 must slow down by to count")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *report == "" || *history == "" {
		return errors.New("-report and -history are required")
	}
	nowReps, err := readReports(*report)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*history, 0o750); err != nil {
		return err
	}
	past, err := readHistory(*history, now.Add(-*keep))
	if err != nil {
		return err
	}
	slower := false
	for _, r := range nowReps {
		host, ms := trend.Compare(past, r)
		loadtest.TrendMarkdown(stdout, r, host, ms)
		_, _ = fmt.Fprintln(stdout)
		for _, m := range ms {
			slower = slower || m.Regressed
		}
	}
	if err := save(*history, now, *report); err != nil {
		return err
	}
	if slower {
		return errSlower
	}
	return nil
}

func readReports(path string) ([]*loadtest.Report, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator's own flag
	if err != nil {
		return nil, err
	}
	var reps []*loadtest.Report
	if err := json.Unmarshal(b, &reps); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return reps, nil
}

// readHistory reads every saved run, oldest first, and deletes those saved
// before cutoff.
func readHistory(dir string, cutoff time.Time) ([]*loadtest.Report, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names) // the names are times, so this is oldest first
	var out []*loadtest.Report
	for _, n := range names {
		at, err := time.Parse(stamp, strings.TrimSuffix(n, ".json"))
		if err == nil && at.Before(cutoff) {
			if err := os.Remove(filepath.Join(dir, n)); err != nil {
				return nil, err
			}
			continue
		}
		reps, err := readReports(filepath.Join(dir, n))
		if err != nil {
			return nil, err
		}
		out = append(out, reps...)
	}
	return out, nil
}

const stamp = "20060102T150405Z"

func save(dir string, now time.Time, report string) error {
	b, err := os.ReadFile(report) //nolint:gosec // G304: the operator's own flag
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, now.UTC().Format(stamp)+".json"), b, 0o600) //nolint:gosec // G703: dir is the operator's own flag and the name is a timestamp
}
