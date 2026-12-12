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
	b, err := json.Marshal([]*loadtest.Report{{Movies: 50_000, Embed: loadtest.EmbedFake, Phases: []loadtest.Phase{{Name: "sync", Took: sync}}}})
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
