// Command coverage gates a change on test coverage. It reads a Go coverage
// profile made with -coverpkg=./... and the diff against a base commit, and
// fails when fewer than -min-changed percent of the changed statement lines
// in product code are covered, or when product coverage as a whole falls
// below -floor. `make coverage` runs it; see docs/testing.md.
//
// The test harness runs it with no base to report what one suite ran: per
// package with -packages, as a GitHub notice with -notice, and block by block
// with -blocks, so a later report can compare the suites with the Go tests.
//
// Product code is cmd/mithrandir and internal/..., without the fakes, the
// load test, build tools, other commands and generated sqlc code.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const module = "github.com/SilmarilSoftware/mithrandir/"

// notProduct are path prefixes, relative to the repository, left out of
// product coverage: test doubles, tools and generated code.
var notProduct = []string{
	"cmd/fakellm/", "cmd/fakeplex/", "cmd/plexseed/",
	"internal/fakellm/", "internal/fakeplex/", "internal/loadtest/",
	"internal/buildtools/", "internal/metrics/metricstest/", "internal/telemetry/telemetrytest/",
	"internal/store/internal/db/", "internal/store/storetest/",
}

// isProduct reports whether a repository path is product code.
func isProduct(path string) bool {
	if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
		return false
	}
	if !strings.HasPrefix(path, "internal/") && !strings.HasPrefix(path, "cmd/mithrandir/") {
		return false
	}
	if strings.Contains(path, "/cmd/") && !strings.HasPrefix(path, "cmd/mithrandir/") {
		return false
	}
	for _, p := range notProduct {
		if strings.HasPrefix(path, p) {
			return false
		}
	}
	return true
}

// block is one statement block of a coverage profile.
type block struct {
	start, end int
	stmts      int
	covered    bool
}

// profile maps a repository path to its blocks, each block once: a
// -coverpkg profile lists a block for every test binary, so a block counts
// as covered when any of them ran it.
type profile map[string]map[[2]int]*block

var profileLine = regexp.MustCompile(`^(.+\.go):(\d+)\.\d+,(\d+)\.\d+ (\d+) (\d+)$`)

func readProfile(r io.Reader) (profile, error) {
	p := profile{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "mode:") || line == "" {
			continue
		}
		m := profileLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("coverage: bad profile line %q", line)
		}
		path := strings.TrimPrefix(m[1], module)
		start, _ := strconv.Atoi(m[2])
		end, _ := strconv.Atoi(m[3])
		stmts, _ := strconv.Atoi(m[4])
		count, _ := strconv.Atoi(m[5])
		if p[path] == nil {
			p[path] = map[[2]int]*block{}
		}
		key := [2]int{start, end}
		b := p[path][key]
		if b == nil {
			b = &block{start: start, end: end, stmts: stmts}
			p[path][key] = b
		}
		b.covered = b.covered || count > 0
	}
	return p, sc.Err()
}

// merge adds q's blocks to p; a block ran if it ran in either.
func (p profile) merge(q profile) {
	for path, blocks := range q {
		if p[path] == nil {
			p[path] = map[[2]int]*block{}
		}
		for key, b := range blocks {
			if have := p[path][key]; have != nil {
				have.covered = have.covered || b.covered
			} else {
				p[path][key] = b
			}
		}
	}
}

// total is the share of product statements covered.
func (p profile) total() (covered, all int) {
	for path, blocks := range p {
		if !isProduct(path) {
			continue
		}
		for _, b := range blocks {
			all += b.stmts
			if b.covered {
				covered += b.stmts
			}
		}
	}
	return covered, all
}

// lineState says whether a line holds a statement, and whether it ran. A
// line in several blocks counts as covered when any of them ran.
func (p profile) lineState(path string, line int) (statement, covered bool) {
	for _, b := range p[path] {
		if b.stmts > 0 && line >= b.start && line <= b.end {
			statement = true
			covered = covered || b.covered
		}
	}
	return statement, covered
}

var (
	hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@`)
	ansi       = regexp.MustCompile("\x1b\\[[0-9;]*m")
)

// movedColor is the colour diffArgs gives added lines git found moved from
// elsewhere in the diff. No other line of the diff gets it.
const movedColor = "\x1b[35m"

// diffArgs are the git arguments for the diff changedLines reads. Renamed
// files are paired up, so a file that only moved has no changed lines, and
// blocks of code moved within or between files, even to a new indentation,
// are coloured movedColor. Every other line is left uncoloured.
func diffArgs(base string) []string {
	return []string{
		"-c", "color.diff.newMoved=magenta", "-c", "color.diff.newMovedAlternative=magenta",
		"-c", "color.diff.oldMoved=normal", "-c", "color.diff.oldMovedAlternative=normal",
		"-c", "color.diff.new=normal", "-c", "color.diff.old=normal",
		"-c", "color.diff.meta=normal", "-c", "color.diff.frag=normal", "-c", "color.diff.func=normal",
		"-c", "color.diff.context=normal", "-c", "color.diff.whitespace=normal",
		"diff", "-U0", "-M", "--color=always", "--color-moved=blocks",
		"--color-moved-ws=allow-indentation-change", base, "--", "*.go",
	}
}

// changedLines reads a `git diff -U0` and returns the added or changed line
// numbers of each product file. An added line coloured movedColor is code
// that moved, not code that changed, and is left out: refactoring code does
// not make it new, while any line edited on the way is still counted.
func changedLines(r io.Reader) (map[string][]int, error) {
	sets := map[string]map[int]bool{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	file, inHunk, next := "", false, 0
	for sc.Scan() {
		raw := sc.Text()
		line := ansi.ReplaceAllString(raw, "")
		switch {
		case strings.HasPrefix(line, "diff "):
			file, inHunk = "", false
		case !inHunk && strings.HasPrefix(line, "+++ "):
			file = strings.TrimPrefix(strings.TrimPrefix(line, "+++ "), "b/")
			if !isProduct(file) {
				file = ""
			}
		case strings.HasPrefix(line, "@@ ") && file != "":
			m := hunkHeader.FindStringSubmatch(line)
			if m == nil {
				return nil, fmt.Errorf("coverage: bad hunk header %q", line)
			}
			start, _ := strconv.Atoi(m[1])
			n := 1
			if m[2] != "" {
				n, _ = strconv.Atoi(m[2])
			}
			if sets[file] == nil {
				sets[file] = map[int]bool{}
			}
			for i := range n {
				sets[file][start+i] = true
			}
			inHunk, next = true, start
		case inHunk && file != "" && strings.HasPrefix(line, "+"):
			if strings.HasPrefix(raw, movedColor) {
				delete(sets[file], next)
			}
			next++
		}
	}
	out := map[string][]int{}
	for f, set := range sets {
		for n := range set {
			out[f] = append(out[f], n)
		}
		sort.Ints(out[f])
	}
	return out, sc.Err()
}

// result is what the gate found. diffed is false when no base was given, so
// there are no changed lines to report.
type result struct {
	diffed                       bool
	changedStmts, changedCovered int
	uncovered                    map[string][]int
	covered, all                 int
}

func check(p profile, changed map[string][]int) result {
	r := result{uncovered: map[string][]int{}}
	r.covered, r.all = p.total()
	for path, lines := range changed {
		for _, n := range lines {
			stmt, cov := p.lineState(path, n)
			if !stmt {
				continue
			}
			r.changedStmts++
			if cov {
				r.changedCovered++
			} else {
				r.uncovered[path] = append(r.uncovered[path], n)
			}
		}
	}
	return r
}

func pct(a, b int) float64 {
	if b == 0 {
		return 100
	}
	return 100 * float64(a) / float64(b)
}

// ranges writes line numbers as 12-14, 20.
func ranges(lines []int) string {
	sort.Ints(lines)
	var parts []string
	for i := 0; i < len(lines); {
		j := i
		for j+1 < len(lines) && lines[j+1] == lines[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, strconv.Itoa(lines[i]))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", lines[i], lines[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// report writes a Markdown summary and says whether the gate passes.
func report(w io.Writer, r result, minChanged, floor float64) bool {
	var b strings.Builder
	ok := summarize(&b, r, minChanged, floor)
	_, _ = io.WriteString(w, b.String())
	return ok
}

func summarize(b *strings.Builder, r result, minChanged, floor float64) bool {
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(b, format, a...) }
	ok := true
	total := pct(r.covered, r.all)
	say("### Coverage\n\n")
	say("- Product code: %.1f%% (%d of %d statements)", total, r.covered, r.all)
	if floor > 0 {
		say("; floor %.1f%%", floor)
	}
	say("\n")
	if total < floor {
		ok = false
		say("  - **Below the floor.** Add tests for the code this change leaves untested.\n")
	}
	if !r.diffed {
		return ok
	}
	if r.changedStmts == 0 {
		say("- Changed lines: no changed statements in product code\n")
		return ok
	}
	changed := pct(r.changedCovered, r.changedStmts)
	say("- Changed lines: %.1f%% (%d of %d statement lines); minimum %.0f%%\n", changed, r.changedCovered, r.changedStmts, minChanged)
	if changed < minChanged {
		ok = false
		say("  - **Below the minimum.**\n")
	}
	paths := make([]string, 0, len(r.uncovered))
	for p := range r.uncovered {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		say("  - Not run by any test: `%s` lines %s\n", p, ranges(r.uncovered[p]))
	}
	return ok
}

// pkgCoverage is one top-level package's product statements and how many ran.
type pkgCoverage struct {
	name         string
	covered, all int
}

// packageOf is a product file's top-level package, such as internal/store
// or cmd/mithrandir.
func packageOf(path string) string {
	parts := strings.SplitN(path, "/", 3)
	if len(parts) < 3 {
		return parts[0]
	}
	return parts[0] + "/" + parts[1]
}

// byPackage sums product statements by top-level package, largest first.
func (p profile) byPackage() []pkgCoverage {
	sums := map[string]*pkgCoverage{}
	for path, blocks := range p {
		if !isProduct(path) {
			continue
		}
		name := packageOf(path)
		if sums[name] == nil {
			sums[name] = &pkgCoverage{name: name}
		}
		for _, b := range blocks {
			sums[name].all += b.stmts
			if b.covered {
				sums[name].covered += b.stmts
			}
		}
	}
	out := make([]pkgCoverage, 0, len(sums))
	for _, s := range sums {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].all != out[j].all {
			return out[i].all > out[j].all
		}
		return out[i].name < out[j].name
	})
	return out
}

// packageTable writes each package's coverage as a Markdown table.
func packageTable(w io.Writer, p profile) {
	var b strings.Builder
	b.WriteString("\n| Package | Covered | Statements |\n| --- | ---: | ---: |\n")
	for _, c := range p.byPackage() {
		fmt.Fprintf(&b, "| %s | %.1f%% | %d |\n", c.name, pct(c.covered, c.all), c.all)
	}
	_, _ = io.WriteString(w, b.String())
}

// notice is a GitHub Actions workflow command that puts product coverage,
// and that of each package something ran in, on the run's summary page.
func notice(title string, p profile) string {
	covered, all := p.total()
	var b strings.Builder
	fmt.Fprintf(&b, "Product code %.1f%% (%d of %d statements)", pct(covered, all), covered, all)
	for _, c := range p.byPackage() {
		if c.covered > 0 {
			fmt.Fprintf(&b, "\n%s %.1f%%", strings.TrimPrefix(c.name, "internal/"), pct(c.covered, c.all))
		}
	}
	return "::notice title=" + escapeProperty(title) + "::" + escapeData(b.String())
}

// escapeData and escapeProperty escape a workflow command's message and
// property values, as GitHub's toolkit does.
func escapeData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

func escapeProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(escapeData(s))
}

// writeBlocks writes the product blocks that ran, one per line as "path
// start end statements", between marker lines inside a folded group of the
// GitHub log, so a report can read them back from the log.
func writeBlocks(w io.Writer, name string, p profile) {
	var b strings.Builder
	fmt.Fprintf(&b, "::group::Covered blocks (%s)\ncoverage: covered blocks of %s begin\n", name, name)
	paths := make([]string, 0, len(p))
	for path := range p {
		if isProduct(path) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for _, path := range paths {
		blocks := make([]*block, 0, len(p[path]))
		for _, bl := range p[path] {
			if bl.covered && bl.stmts > 0 {
				blocks = append(blocks, bl)
			}
		}
		sort.Slice(blocks, func(i, j int) bool {
			if blocks[i].start != blocks[j].start {
				return blocks[i].start < blocks[j].start
			}
			return blocks[i].end < blocks[j].end
		})
		for _, bl := range blocks {
			fmt.Fprintf(&b, "%s %d %d %d\n", path, bl.start, bl.end, bl.stmts)
		}
	}
	fmt.Fprintf(&b, "coverage: covered blocks of %s end\n::endgroup::\n", name)
	_, _ = io.WriteString(w, b.String())
}

func main() { os.Exit(run()) }

func run() int {
	ctx := context.Background()
	profilePath := flag.String("profile", "bin/coverage.out", "coverage profiles made with -coverpkg=./..., comma-separated; a block ran if it ran in any")
	base := flag.String("base", "", "commit to diff against; empty checks only the floor")
	minChanged := flag.Float64("min-changed", 90, "minimum percent of changed statement lines covered")
	floor := flag.Float64("floor", 0, "minimum percent of product statements covered")
	markdown := flag.String("markdown", "", "also write the report to this file, for the ci job's summary page")
	packages := flag.Bool("packages", false, "also report each top-level package's coverage")
	title := flag.String("notice", "", "also print a GitHub notice with this title giving coverage per package")
	blocks := flag.String("blocks", "", "also print the product blocks that ran, under this name, in a folded group of the GitHub log")
	flag.Parse()

	p := profile{}
	for _, path := range strings.Split(*profilePath, ",") {
		f, err := os.Open(path) //nolint:gosec // G304: profiles named by the Makefile or the harness
		if err != nil {
			fail(err)
		}
		q, err := readProfile(f)
		_ = f.Close()
		if err != nil {
			fail(err)
		}
		p.merge(q)
	}
	changed := map[string][]int{}
	if *base != "" {
		// Diff from where the branch left base, so commits on base since
		// then do not count as this change's.
		mb, err := exec.CommandContext(ctx, "git", "merge-base", *base, "HEAD").Output() //nolint:gosec // G204: base comes from the Makefile or the person running it
		if err != nil {
			fail(fmt.Errorf("coverage: git merge-base %s HEAD: %w", *base, err))
		}
		out, err := exec.CommandContext(ctx, "git", diffArgs(strings.TrimSpace(string(mb)))...).Output() //nolint:gosec // G204: the merge base is a commit hash git printed
		if err != nil {
			fail(fmt.Errorf("coverage: git diff %s: %w", *base, err))
		}
		if changed, err = changedLines(strings.NewReader(string(out))); err != nil {
			fail(err)
		}
	}
	w := io.Writer(os.Stdout)
	if s := os.Getenv("GITHUB_STEP_SUMMARY"); s != "" {
		if sf, err := os.OpenFile(s, os.O_APPEND|os.O_WRONLY, 0o600); err == nil { //nolint:gosec // G304: the path is the runner's step summary file
			defer func() { _ = sf.Close() }()
			w = io.MultiWriter(w, sf)
		}
	}
	if *markdown != "" {
		mf, err := os.Create(*markdown)
		if err != nil {
			fail(err)
		}
		defer func() { _ = mf.Close() }()
		w = io.MultiWriter(w, mf)
	}
	r := check(p, changed)
	r.diffed = *base != ""
	ok := report(w, r, *minChanged, *floor)
	if *packages {
		packageTable(w, p)
	}
	if *title != "" {
		fmt.Println(notice(*title, p))
	}
	if *blocks != "" {
		writeBlocks(os.Stdout, *blocks, p)
	}
	if !ok {
		return 1
	}
	return 0
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(2)
}
