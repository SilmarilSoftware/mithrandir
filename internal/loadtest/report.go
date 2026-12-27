package loadtest

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// Markdown writes the reports as one Markdown document, one section per run.
func Markdown(w io.Writer, reps []*Report) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }
	p("# Mithrandir load test")
	p("")
	for _, r := range reps {
		p("## %s movies, %s shows (%s episodes), %s embedder", count(r.Movies), count(r.Shows), count(r.Episodes), r.Embed)
		p("")
		host := ""
		if r.HostSpeed > 0 {
			host = fmt.Sprintf(" The host hashed %.0f MiB/s.", r.HostSpeed)
		}
		history := ""
		if r.JobHistory > 0 {
			history = fmt.Sprintf(" The first user had %s finished jobs already.", count(r.JobHistory))
		}
		p("App peak memory %.0f MB, CPU %s in all. Started %s.%s%s", r.AppPeakRSSMB, r.AppCPU.Round(time.Second), r.Started.Format(time.RFC3339), host, history)
		p("")
		p("### Phases")
		p("")
		p("| Phase | Took | Items | Items/s | App cores | Peak RSS MB | DB MB |")
		p("| --- | --: | --: | --: | --: | --: | --: |")
		for _, ph := range r.Phases {
			rate := "-"
			if ph.Items > 0 && ph.Took > 0 {
				rate = fmt.Sprintf("%.0f", float64(ph.Items)/ph.Took.Seconds())
			}
			p("| %s | %s | %s | %s | %.1f | %.0f | %.0f |", ph.Name, dur(ph.Took), count(int(ph.Items)), rate, ph.CPUCores, ph.PeakRSSMB, ph.DBMB)
		}
		p("")
		p("### API latency while the app works")
		p("")
		p("Each probe calls the API on a beat during each phase. p50, p95 and max are in milliseconds.")
		p("")
		p("| Phase | Probe | Calls | Errors | p50 | p95 | Max |")
		p("| --- | --- | --: | --: | --: | --: | --: |")
		var errs []string
		for _, s := range r.Probes {
			p("| %s | %s | %d | %d | %s | %s | %s |", s.Phase, s.Probe, s.Count, s.Errors, ms(s.P50), ms(s.P95), ms(s.Max))
			if s.FirstErrorText != "" {
				errs = append(errs, fmt.Sprintf("- %s in %s: %s", s.Probe, s.Phase, oneLine(s.FirstErrorText)))
			}
		}
		if len(errs) > 0 {
			p("")
			p("First error of each failing probe:")
			p("")
			for _, e := range errs {
				p("%s", e)
			}
		}
		p("")
		p("### In-process steps")
		p("")
		p("| Step | Took | Allocated MB | Result |")
		p("| --- | --: | --: | --- |")
		for _, c := range r.Components {
			p("| %s | %s | %.0f | %s |", c.Name, dur(c.Took), c.AllocMB, c.Detail)
		}
		if r.TV != nil {
			p("")
			p("### Projected TV sync (every episode an item)")
			p("")
			p("%s episodes of %s shows in %s (%.0f/s; reading Plex's pages %s), database +%.0f MB, about %d tokens per episode document.",
				count(r.TV.Episodes), count(r.TV.Shows), dur(r.TV.Took), r.TV.PerSecond, dur(r.TV.FetchTook), r.TV.DBGrowthMB, r.TV.DocTokens)
		}
		if b := r.Builtin; b != nil {
			p("")
			p("### Builtin embedder")
			p("")
			p("%d documents in %s: %.1f documents/s in this process. At that speed the movies take %s to embed.", b.Docs, dur(b.Took), b.DocsPerSecond, dur(b.ProjectedMovies))
			if b.ProjectedEpisodes > 0 {
				p("Every episode as its own document would take %s more.", dur(b.ProjectedEpisodes))
			}
		}
		if len(r.Tables) > 0 {
			p("")
			p("### Largest tables")
			p("")
			p("| Table | Rows | MB with indexes |")
			p("| --- | --: | --: |")
			for i, t := range r.Tables {
				if i == 12 {
					break
				}
				p("| %s | %s | %.1f |", t.Name, count(int(t.Rows)), t.SizeMB)
			}
		}
		if len(r.SecondUser) > 0 {
			p("")
			p("### Second user of the same server")
			p("")
			p("What the second user's first sync and index, the phases marked (user 2), added to the database.")
			p("")
			p("| Table | Rows added | MB added |")
			p("| --- | --: | --: |")
			var rows int64
			var mb float64
			for _, t := range r.SecondUser {
				p("| %s | %s | %.1f |", t.Name, count(int(t.Rows)), t.SizeMB)
				rows, mb = rows+t.Rows, mb+t.SizeMB
			}
			p("| all tables | %s | %.1f |", count(int(rows)), mb)
		}
		if len(r.Notes) > 0 {
			p("")
			for _, n := range r.Notes {
				p("- %s", n)
			}
		}
		p("")
	}
}

func ms(d time.Duration) string { return fmt.Sprintf("%.0f", float64(d)/float64(time.Millisecond)) }

func dur(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%.0f ms", float64(d)/float64(time.Millisecond))
	case d < time.Minute:
		return fmt.Sprintf("%.1f s", d.Seconds())
	default:
		return d.Round(time.Second).String()
	}
}

// count writes n with thousands separators.
func count(n int) string {
	if n < 0 {
		return "-" + count(-n)
	}
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
