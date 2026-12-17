package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIsProduct(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"internal/chat/chat.go":                 true,
		"cmd/mithrandir/main.go":                true,
		"internal/chat/chat_test.go":            false,
		"internal/fakeplex/fake.go":             false,
		"internal/loadtest/run.go":              false,
		"internal/ai/cmd/fetchmodel/main.go":    false,
		"internal/store/internal/db/models.go":  false,
		"internal/store/storetest/storetest.go": false,
		"internal/buildtools/doc.go":            false,
		"cmd/fakeplex/main.go":                  false,
		"web/src/app.ts":                        false,
		"internal/web/embed.go":                 true,
	} {
		if got := isProduct(path); got != want {
			t.Errorf("isProduct(%q) = %v, want %v", path, got, want)
		}
	}
}

const testProfile = `mode: atomic
github.com/SilmarilSoftware/mithrandir/internal/chat/chat.go:10.2,12.3 2 1
github.com/SilmarilSoftware/mithrandir/internal/chat/chat.go:14.2,16.3 2 0
github.com/SilmarilSoftware/mithrandir/internal/chat/chat.go:14.2,16.3 2 3
github.com/SilmarilSoftware/mithrandir/internal/chat/chat.go:20.2,22.3 1 0
github.com/SilmarilSoftware/mithrandir/internal/fakeplex/fake.go:1.1,9.2 50 0
`

func TestCheck(t *testing.T) {
	t.Parallel()
	p, err := readProfile(strings.NewReader(testProfile))
	if err != nil {
		t.Fatal(err)
	}
	diff := `diff --git a/internal/chat/chat.go b/internal/chat/chat.go
--- a/internal/chat/chat.go
+++ b/internal/chat/chat.go
@@ -9,0 +10,2 @@ func f() {
@@ -15 +15 @@ func f() {
@@ -19,0 +20,3 @@ func g() {
@@ -30,2 +29,0 @@ func h() {
diff --git a/internal/fakeplex/fake.go b/internal/fakeplex/fake.go
--- a/internal/fakeplex/fake.go
+++ b/internal/fakeplex/fake.go
@@ -1 +1 @@
`
	changed, err := changedLines(strings.NewReader(diff))
	if err != nil {
		t.Fatal(err)
	}
	r := check(p, changed)
	// Lines 10, 11 (first block, run), 15 (second block, run by one of two
	// test binaries), 20, 21, 22 (third block, never run). Line 1 of the
	// fake is not product code; the deleted lines add nothing.
	if r.changedStmts != 6 || r.changedCovered != 3 {
		t.Errorf("changed = %d of %d covered, want 3 of 6", r.changedCovered, r.changedStmts)
	}
	if got := ranges(r.uncovered["internal/chat/chat.go"]); got != "20-22" {
		t.Errorf("uncovered = %q, want 20-22", got)
	}
	// 4 of 5 product statements; the fake's 50 are left out.
	if r.covered != 4 || r.all != 5 {
		t.Errorf("total = %d of %d, want 4 of 5", r.covered, r.all)
	}
}

func TestReport(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		r             result
		min, floor    float64
		want          bool
		wantInSummary string
	}{
		{"passes", result{diffed: true, changedStmts: 10, changedCovered: 9, covered: 90, all: 100}, 90, 87, true, "90.0% (9 of 10"},
		{"too few changed lines covered", result{diffed: true, changedStmts: 10, changedCovered: 8, covered: 90, all: 100}, 90, 87, false, "Below the minimum"},
		{"below the floor", result{covered: 86, all: 100}, 90, 87, false, "Below the floor"},
		{"no changed statements", result{diffed: true, covered: 90, all: 100}, 90, 87, true, "no changed statements"},
		{"no base, no floor", result{covered: 30, all: 100}, 90, 0, true, "30.0% (30 of 100 statements)\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var b strings.Builder
			if got := report(&b, tt.r, tt.min, tt.floor); got != tt.want {
				t.Errorf("report = %v, want %v\n%s", got, tt.want, b.String())
			}
			if !strings.Contains(b.String(), tt.wantInSummary) {
				t.Errorf("summary lacks %q:\n%s", tt.wantInSummary, b.String())
			}
		})
	}
}

// A harness suite's profile counts against every product block, which the
// second profile lists unrun: per package, as a GitHub notice and block by
// block for the coverage report.
func TestSuiteReport(t *testing.T) {
	t.Parallel()
	suite, err := readProfile(strings.NewReader(`mode: set
github.com/SilmarilSoftware/mithrandir/internal/plex/pms.go:10.2,12.3 3 1
github.com/SilmarilSoftware/mithrandir/internal/fakeplex/fake.go:1.1,9.2 50 1
`))
	if err != nil {
		t.Fatal(err)
	}
	all, err := readProfile(strings.NewReader(`mode: set
github.com/SilmarilSoftware/mithrandir/internal/plex/pms.go:10.2,12.3 3 0
github.com/SilmarilSoftware/mithrandir/internal/plex/pms.go:20.2,21.3 1 0
github.com/SilmarilSoftware/mithrandir/internal/store/store.go:5.2,8.3 4 0
github.com/SilmarilSoftware/mithrandir/cmd/mithrandir/main.go:3.2,4.3 2 0
`))
	if err != nil {
		t.Fatal(err)
	}
	p := profile{}
	p.merge(suite)
	p.merge(all)

	if got, want := p.byPackage(), []pkgCoverage{
		{"internal/plex", 3, 4}, {"internal/store", 0, 4}, {"cmd/mithrandir", 0, 2},
	}; !slices.Equal(got, want) {
		t.Errorf("byPackage = %v, want %v", got, want)
	}

	var table strings.Builder
	packageTable(&table, p)
	if !strings.Contains(table.String(), "| internal/plex | 75.0% | 4 |") {
		t.Errorf("table lacks internal/plex:\n%s", table.String())
	}

	// Packages nothing ran in are left out. The percent signs and line
	// breaks are escaped, as GitHub reads them, and so are the title's colon
	// and comma.
	want := "::notice title=Harness coverage%3A plex%2C real::Product code 30.0%25 (3 of 10 statements)%0Aplex 75.0%25"
	if got := notice("Harness coverage: plex, real", p); got != want {
		t.Errorf("notice =\n%s\nwant\n%s", got, want)
	}

	var blocks strings.Builder
	writeBlocks(&blocks, "plex", p)
	wantBlocks := "::group::Covered blocks (plex)\ncoverage: covered blocks of plex begin\ninternal/plex/pms.go 10 12 3\ncoverage: covered blocks of plex end\n::endgroup::\n"
	if blocks.String() != wantBlocks {
		t.Errorf("blocks =\n%s\nwant\n%s", blocks.String(), wantBlocks)
	}
}

func TestRanges(t *testing.T) {
	t.Parallel()
	if got := ranges([]int{20, 3, 4, 5, 9}); got != "3-5, 9, 20" {
		t.Errorf("ranges = %q", got)
	}
}

// Code that only moved, to another file or a new indentation, or in a
// renamed file, is not changed; a line edited on the way is.
func TestChangedLinesLeavesOutMovedCode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(path, body string) {
		t.Helper()
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	moved := `func Describe(title string, year int) string {
	label := strings.TrimSpace(title)
	if year > 0 {
		label = fmt.Sprintf("%s (%d)", label, year)
	}
	return label
}
`
	git("init", "-q", "-b", "main")
	write("internal/films/films.go", "package films\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\n\n"+moved)
	write("internal/films/names.go", "package films\n\n// Names lists films by name, one per line, for the export.\nfunc Names(films []string) string {\n\treturn strings.Join(films, \"\\n\")\n}\n")
	git("add", ".")
	git("commit", "-q", "-m", "base")
	base := strings.TrimSpace(git("rev-parse", "HEAD"))

	// Describe moves to describe.go inside a type, one line of it edited,
	// and a new line added; names.go is renamed untouched.
	write("internal/films/films.go", "package films\n")
	indented := strings.ReplaceAll(moved, "\n\t", "\n\t\t")
	indented = strings.Replace(indented, "if year > 0 {", "if year >= 1900 {", 1)
	write("internal/films/describe.go", "package films\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\n\ntype describer struct{}\n\nfunc (describer) all() {\n\t"+
		strings.ReplaceAll(indented, "\n", "\n\t")+"}\n")
	if err := os.Rename(filepath.Join(dir, "internal/films/names.go"), filepath.Join(dir, "internal/films/list.go")); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "move")

	changed, err := changedLines(strings.NewReader(git(diffArgs(base)...)))
	if err != nil {
		t.Fatal(err)
	}
	if got := changed["internal/films/list.go"]; len(got) != 0 {
		t.Errorf("renamed file changed lines = %v, want none", got)
	}
	src, err := os.ReadFile(filepath.Join(dir, "internal/films/describe.go"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(src), "\n")
	for _, n := range changed["internal/films/describe.go"] {
		if l := lines[n-1]; strings.Contains(l, "TrimSpace") || strings.Contains(l, "Sprintf") || strings.Contains(l, "return label") {
			t.Errorf("describe.go line %d %q counted as changed, but it only moved", n, l)
		}
	}
	edited := false
	for _, n := range changed["internal/films/describe.go"] {
		if strings.Contains(lines[n-1], "year >= 1900") {
			edited = true
		}
	}
	if !edited {
		t.Errorf("describe.go changed lines = %v, want the edited `if` among them", changed["internal/films/describe.go"])
	}
}
