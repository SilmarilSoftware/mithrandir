package loadtest

import (
	"strings"
	"testing"
	"time"
)

func rep(movies int, sync, browseP95 time.Duration) *Report {
	return &Report{
		Movies: movies, Embed: EmbedFake,
		Phases: []Phase{{Name: "sync", Took: sync}},
		Probes: []ProbeStats{{Phase: "sync", Probe: "browse", P95: browseP95}},
	}
}

func TestTrendFlagsOnlyRealSlowdowns(t *testing.T) {
	trend := Trend{Window: 3, MinRuns: 3, Worse: 0.15, Phase: 2 * time.Second, Probe: 50 * time.Millisecond}
	s, ms := time.Second, time.Millisecond
	steady := []*Report{
		rep(50_000, 999*s, 9*s), // outside the window of three
		rep(50_000, 100*s, 200*ms), rep(50_000, 110*s, 210*ms), rep(50_000, 90*s, 190*ms),
		rep(5_000, 1*s, 1*ms), // another size never counts
	}
	for name, tc := range map[string]struct {
		history      []*Report
		now          *Report
		sync, browse bool
		syncMedian   time.Duration
	}{
		"steady":                  {steady, rep(50_000, 105*s, 205*ms), false, false, 100 * s},
		"sync 20% slower":         {steady, rep(50_000, 120*s, 205*ms), true, false, 100 * s},
		"probe 50% slower":        {steady, rep(50_000, 100*s, 300*ms), false, true, 100 * s},
		"too few runs to judge":   {steady[1:3], rep(50_000, 300*s, 900*ms), false, false, 105 * s},
		"fast metric, tiny jump":  {[]*Report{rep(50_000, s, 10*ms), rep(50_000, s, 10*ms), rep(50_000, s, 10*ms)}, rep(50_000, 2*s, 40*ms), false, false, s},
		"faster is never flagged": {steady, rep(50_000, 10*s, 10*ms), false, false, 100 * s},
	} {
		t.Run(name, func(t *testing.T) {
			got := trend.Compare(tc.history, tc.now)
			if len(got) != 2 {
				t.Fatalf("metrics = %+v, want sync and browse", got)
			}
			if got[0].Regressed != tc.sync || got[1].Regressed != tc.browse {
				t.Errorf("regressed sync=%v browse=%v, want %v %v (%+v)", got[0].Regressed, got[1].Regressed, tc.sync, tc.browse, got)
			}
			if got[0].Median != tc.syncMedian {
				t.Errorf("sync median = %v, want %v", got[0].Median, tc.syncMedian)
			}
		})
	}
}

func TestTrendMarkdownMarksSlowerMetrics(t *testing.T) {
	var b strings.Builder
	now := rep(50_000, 120*time.Second, 0)
	TrendMarkdown(&b, now, []Metric{
		{Name: "sync", Now: 120 * time.Second, Median: 100 * time.Second, Runs: 3, Regressed: true},
		{Name: "first", Now: time.Second},
	})
	for _, want := range []string{"50000 movies", "| sync | 2m0s | 1m40s | 3 | +20% **slower** |", "| first | 1s | 0s | 0 | - |"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("markdown lacks %q:\n%s", want, b.String())
		}
	}
}
