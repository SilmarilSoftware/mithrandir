package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/loadtest"
)

func writeReport(t *testing.T, path string, sync time.Duration) {
	t.Helper()
	writeRun(t, path, sync, 0)
}

// writeRun writes a report whose host read host MiB/s (zero for none).
func writeRun(t *testing.T, path string, sync time.Duration, host float64) {
	t.Helper()
	b, err := json.Marshal([]*loadtest.Report{{Movies: 50_000, Embed: loadtest.EmbedFake, HostSpeed: host, Phases: []loadtest.Phase{{Name: "sync", Took: sync}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPerfcheckKeepsAMonthAndFailsASlowNight(t *testing.T) {
	hist, report := t.TempDir(), filepath.Join(t.TempDir(), "report.json")
	day := time.Date(2026, 12, 1, 9, 41, 0, 0, time.UTC)
	// A stale run from 40 days back that would drag the median up.
	writeReport(t, filepath.Join(hist, day.AddDate(0, 0, -40).Format(stamp)+".json"), time.Hour)
	for i, took := range []time.Duration{100, 104, 98} {
		writeReport(t, report, took*time.Second)
		var out strings.Builder
		if err := run([]string{"-report", report, "-history", hist}, &out, day.AddDate(0, 0, i)); err != nil {
			t.Fatalf("night %d: %v\n%s", i, err, out.String())
		}
	}
	if ents, _ := os.ReadDir(hist); len(ents) != 3 {
		t.Errorf("history holds %d runs, want 3 (the 40-day-old one dropped)", len(ents))
	}

	writeReport(t, report, 130*time.Second)
	var out strings.Builder
	err := run([]string{"-report", report, "-history", hist}, &out, day.AddDate(0, 0, 3))
	if !errors.Is(err, errSlower) {
		t.Fatalf("a 30%% slower night = %v, want errSlower", err)
	}
	if !strings.Contains(out.String(), "| sync | 2m10s | 1m40s | 3 | +30% **slower** |") {
		t.Errorf("table:\n%s", out.String())
	}
	if ents, _ := os.ReadDir(hist); len(ents) != 4 {
		t.Errorf("a slow night is still saved: history holds %d runs, want 4", len(ents))
	}
}

func TestPerfcheckReportsButDoesNotJudgeASlowHost(t *testing.T) {
	hist, report := t.TempDir(), filepath.Join(t.TempDir(), "report.json")
	day := time.Date(2026, 12, 1, 9, 41, 0, 0, time.UTC)
	night := func(i int, sync time.Duration, host float64) (string, error) {
		writeRun(t, report, sync, host)
		var out strings.Builder
		err := run([]string{"-report", report, "-history", hist}, &out, day.AddDate(0, 0, i))
		return out.String(), err
	}
	for i, took := range []time.Duration{100, 104, 98} {
		if out, err := night(i, took*time.Second, 1000); err != nil {
			t.Fatalf("night %d: %v\n%s", i, err, out)
		}
	}

	// Twice as slow on a host that hashed 30% slower: reported, not failed.
	out, err := night(3, 200*time.Second, 770)
	if err != nil {
		t.Fatalf("a night on a busy host = %v, want no failure\n%s", err, out)
	}
	for _, want := range []string{"| host speed | 770 MiB/s | 1000 MiB/s | 3 | +30% **slow host** |", "reported but not judged", "| sync | 3m20s | 1m40s | 3 | +100% |"} {
		if !strings.Contains(out, want) {
			t.Errorf("busy night lacks %q:\n%s", want, out)
		}
	}
	if ents, _ := os.ReadDir(hist); len(ents) != 4 {
		t.Errorf("the busy night is saved for the host's median: history holds %d runs, want 4", len(ents))
	}

	// The next usual night is judged against the usual ones only.
	out, err = night(4, 120*time.Second, 1000)
	if !errors.Is(err, errSlower) || !strings.Contains(out, "| sync | 2m0s | 1m40s | 3 | +20% **slower** |") {
		t.Errorf("a 20%% slower usual night after a busy one = %v, want errSlower against the usual median:\n%s", err, out)
	}
}

func TestPerfcheckNeedsItsFlags(t *testing.T) {
	if err := run(nil, &strings.Builder{}, time.Now()); err == nil {
		t.Error("no flags: want an error")
	}
	bad := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-report", bad, "-history", t.TempDir()}, &strings.Builder{}, time.Now()); err == nil {
		t.Error("a broken report: want an error")
	}
}
