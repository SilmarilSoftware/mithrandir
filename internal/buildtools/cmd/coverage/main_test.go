package main

import (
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
		{"passes", result{changedStmts: 10, changedCovered: 9, covered: 90, all: 100}, 90, 87, true, "90.0% (9 of 10"},
		{"too few changed lines covered", result{changedStmts: 10, changedCovered: 8, covered: 90, all: 100}, 90, 87, false, "Below the minimum"},
		{"below the floor", result{covered: 86, all: 100}, 90, 87, false, "Below the floor"},
		{"no changed statements", result{covered: 90, all: 100}, 90, 87, true, "no changed statements"},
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

func TestRanges(t *testing.T) {
	t.Parallel()
	if got := ranges([]int{20, 3, 4, 5, 9}); got != "3-5, 9, 20" {
		t.Errorf("ranges = %q", got)
	}
}
