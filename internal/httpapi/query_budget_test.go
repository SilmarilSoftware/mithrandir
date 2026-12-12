package httpapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

// queryBudgetFile holds, for every read the API serves, how many store
// statements one call runs. `make budgets` rewrites it.
const queryBudgetFile = "../../testdata/budgets/queries.json"

// TestReadsStayInTheirQueryBudget calls every read the API serves, as an
// admin with a row behind every ID, and counts the store statements each
// runs (outside write transactions, after one warm-up call). A read must
// run the same number for a library twice the size, so none grows with the
// library, and exactly its budget: more is a regression, fewer means the
// budget should come down with `make budgets`, so it stays tight.
func TestReadsStayInTheirQueryBudget(t *testing.T) {
	t.Parallel()
	fx := smallFixture(t)
	small := countReads(t, fx)
	large := countReads(t, doubled(fx))

	if os.Getenv("MITHRANDIR_UPDATE_BUDGETS") != "" {
		b, err := json.MarshalIndent(small, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(queryBudgetFile, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(queryBudgetFile)
	if err != nil {
		t.Fatalf("%v; run make budgets", err)
	}
	var budget map[string]int64
	if err := json.Unmarshal(raw, &budget); err != nil {
		t.Fatal(err)
	}
	for _, op := range slices.Sorted(maps.Keys(small)) {
		n := small[op]
		if large[op] != n {
			t.Errorf("%s ran %d statements for %d films and %d for twice as many: it grows with the library", op, n, films(fx), large[op])
		}
		b, ok := budget[op]
		switch {
		case !ok:
			t.Errorf("%s has no query budget; run make budgets and commit %s", op, queryBudgetFile)
		case n > b:
			t.Errorf("%s ran %d statements, over its budget of %d", op, n, b)
		case n < b:
			t.Errorf("%s ran %d statements, under its budget of %d; lower it with make budgets", op, n, b)
		}
	}
	for op := range budget {
		if _, ok := small[op]; !ok {
			t.Errorf("%s has a query budget but the API serves no such read; run make budgets", op)
		}
	}
}

// countReads serves fx and returns the statements each read runs.
func countReads(t *testing.T, fx fakeplex.Fixture) map[string]int64 {
	t.Helper()
	e := newAuthEnvWith(t, testOrigin, fx)
	ids := e.rowsForEveryID(t)
	out := map[string]int64{}
	for _, op := range servedOperations(t, e) {
		if op.method != http.MethodGet || walkSkips[op.key()] {
			continue
		}
		url := ids.url(op)
		e.send(t, ids.admin.s, op.method, url, "")
		before := e.queries.Load()
		status, body := e.send(t, ids.admin.s, op.method, url, "")
		if status >= http.StatusInternalServerError {
			t.Fatalf("%s = %d %v", op.key(), status, body)
		}
		out[op.key()] = e.queries.Load() - before
	}
	return out
}

func smallFixture(t *testing.T) fakeplex.Fixture {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	return fx
}

// doubled is fx with a copy of each film of its first section, under new
// rating keys.
func doubled(fx fakeplex.Fixture) fakeplex.Fixture {
	fx.Sections = slices.Clone(fx.Sections)
	sec := fx.Sections[0]
	movies := slices.Clone(sec.Movies)
	for i, m := range sec.Movies {
		m.RatingKey = strconv.Itoa(80000 + i)
		m.GUID = fmt.Sprintf("plex://movie/copy-%d", i)
		m.Title += " (copy)"
		movies = append(movies, m)
	}
	sec.Movies = movies
	fx.Sections[0] = sec
	return fx
}

func films(fx fakeplex.Fixture) int { return len(fx.Sections[0].Movies) }
