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

func TestPerfcheckKeepsAMonthAndFailsTheThirdSlowNight(t *testing.T) {
	hist, report := t.TempDir(), filepath.Join(t.TempDir(), "report.json")
	day := time.Date(2026, 12, 1, 9, 41, 0, 0, time.UTC)
	// A stale run from 40 days back that would drag the median up.
	writeReport(t, filepath.Join(hist, day.AddDate(0, 0, -40).Format(stamp)+".json"), time.Hour)
	for i, took := range []time.Duration{100, 104, 98, 100, 101, 130, 130} {
		writeReport(t, report, took*time.Second)
		var out strings.Builder
		if err := run([]string{"-report", report, "-history", hist}, &out, day.AddDate(0, 0, i)); err != nil {
			t.Fatalf("night %d: %v\n%s", i, err, out.String())
		}
	}
	if ents, _ := os.ReadDir(hist); len(ents) != 7 {
		t.Errorf("history holds %d runs, want 7 (the 40-day-old one dropped)", len(ents))
	}

	writeReport(t, report, 130*time.Second)
	var out strings.Builder
	err := run([]string{"-report", report, "-history", hist}, &out, day.AddDate(0, 0, 7))
	if !errors.Is(err, errSlower) {
		t.Fatalf("a third 30%% slower night = %v, want errSlower", err)
	}
	if !strings.Contains(out.String(), "| sync | 2m10s | 1m40s | 5 | +30% **slower, 3 runs in a row** |") {
		t.Errorf("table:\n%s", out.String())
	}
	if ents, _ := os.ReadDir(hist); len(ents) != 8 {
		t.Errorf("a slow night is still saved: history holds %d runs, want 8", len(ents))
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
	for i, took := range []time.Duration{100, 104, 98, 100, 101, 120, 120} {
		if out, err := night(i, took*time.Second, 1000); err != nil {
			t.Fatalf("night %d: %v\n%s", i, err, out)
		}
	}

	// Twice as slow on a host that hashed 30% slower: reported, not failed,
	// though it would have been the third slower night.
	out, err := night(7, 200*time.Second, 770)
	if err != nil {
		t.Fatalf("a night on a busy host = %v, want no failure\n%s", err, out)
	}
	for _, want := range []string{"| host speed | 770 MiB/s | 1000 MiB/s | 7 | +30% **slow host** |", "reported but not judged", "| sync | 3m20s | 1m40s | 5 | +100% |"} {
		if !strings.Contains(out, want) {
			t.Errorf("busy night lacks %q:\n%s", want, out)
		}
	}
	if ents, _ := os.ReadDir(hist); len(ents) != 8 {
		t.Errorf("the busy night is saved for the host's median: history holds %d runs, want 8", len(ents))
	}

	// The next usual night is judged with the usual ones only.
	out, err = night(8, 120*time.Second, 1000)
	if !errors.Is(err, errSlower) || !strings.Contains(out, "| sync | 2m0s | 1m40s | 5 | +20% **slower, 3 runs in a row** |") {
		t.Errorf("a third 20%% slower usual night after a busy one = %v, want errSlower against the usual median:\n%s", err, out)
	}
}

// testdata/nights.json holds what the first 13 nights on Railway measured,
// 2026-12-14 to 2026-12-25. Nothing in them got slower: the last two ran the
// same commit, and the rule of the time failed the second (#694). So the
// defaults must pass them all, and still fail a slowdown laid over them.
func TestPerfcheckPassesRealNightsAndFailsARealSlowdown(t *testing.T) {
	nights := func() []*loadtest.Report {
		reps, err := readReports("testdata/nights.json")
		if err != nil || len(reps) != 13 {
			t.Fatalf("%d nights (%v), want 13", len(reps), err)
		}
		return reps
	}
	for name, tc := range map[string]struct {
		phase string
		by    float64
		fails bool
	}{
		"as measured":          {"sync", 1, false},
		"sync 1.5x as slow":    {"sync", 1.5, true},
		"index 1.5x as slow":   {"index", 1.5, true},
		"categorize 3x slower": {"categorize", 3, true},
	} {
		t.Run(name, func(t *testing.T) {
			// Three of the nights come round again with one phase slowed.
			again := nights()[8:11]
			for _, r := range again {
				for i, p := range r.Phases {
					if p.Name == tc.phase {
						r.Phases[i].Took = time.Duration(tc.by * float64(p.Took))
					}
				}
			}
			hist, report := t.TempDir(), filepath.Join(t.TempDir(), "report.json")
			day := time.Date(2026, 12, 14, 9, 41, 0, 0, time.UTC)
			for i, r := range append(nights(), again...) {
				b, err := json.Marshal([]*loadtest.Report{r})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(report, b, 0o600); err != nil {
					t.Fatal(err)
				}
				var out strings.Builder
				err = run([]string{"-report", report, "-history", hist}, &out, day.AddDate(0, 0, i))
				switch {
				case tc.fails && i == 15 && !errors.Is(err, errSlower):
					t.Errorf("the third slower night = %v, want errSlower\n%s", err, out.String())
				case err != nil && (!tc.fails || i < 13):
					t.Errorf("night %d, as measured = %v, want no failure\n%s", i+1, err, out.String())
				}
			}
		})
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
