package store

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// On a one-user instance user_id matches every row, so an index led by
// user_id is no help in finding one item's rows. Without statistics SQLite
// cannot know that and may pick one anyway: before migration 0042 each sync
// page rescanned every facet, GUID and embedding row, and a 5,000-film sync
// held the write lock past the busy timeout.

// TestItemChildTablesIndexTheirForeignKey checks that every table that
// references library_items has an index led by the referencing columns, so
// per-item writes and cascading deletes find an item's rows directly.
func TestItemChildTablesIndexTheirForeignKey(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	fks := itemForeignKeys(t, s)
	if len(fks) == 0 {
		t.Fatal("found no foreign keys to library_items")
	}
	for key, cols := range fks {
		table, _, _ := strings.Cut(key, "#")
		if !hasIndexLedBy(t, s, table, cols) {
			t.Errorf("%s references library_items by %v but has no index led by those columns", table, cols)
		}
	}
}

// itemForeignKeys returns the columns of each foreign key to library_items,
// by "table#id".
func itemForeignKeys(t *testing.T, s *Store) map[string][]string {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), `
		SELECT m.name, f.id, f."from"
		FROM sqlite_schema m JOIN pragma_foreign_key_list(m.name) f
		WHERE m.type = 'table' AND f."table" = 'library_items'
		ORDER BY m.name, f.id, f.seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	fks := map[string][]string{}
	for rows.Next() {
		var table, col string
		var id int
		if err := rows.Scan(&table, &id, &col); err != nil {
			t.Fatal(err)
		}
		key := table + "#" + strconv.Itoa(id)
		fks[key] = append(fks[key], col)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return fks
}

func hasIndexLedBy(t *testing.T, s *Store, table string, cols []string) bool {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), `
		SELECT il.name, ii.name
		FROM pragma_index_list(?1) il JOIN pragma_index_info(il.name) ii
		ORDER BY il.name, ii.seqno`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	indexes := map[string][]string{}
	for rows.Next() {
		var idx, col string
		if err := rows.Scan(&idx, &col); err != nil {
			t.Fatal(err)
		}
		indexes[idx] = append(indexes[idx], col)
	}
	want := map[string]bool{}
	for _, c := range cols {
		want[c] = true
	}
	for _, have := range indexes {
		if len(have) < len(cols) {
			continue
		}
		led := true
		for _, c := range have[:len(cols)] {
			led = led && want[c]
		}
		if led {
			return true
		}
	}
	return false
}

// userWideItemsToFix are queries whose plan still shows a user-wide item
// index. UpsertLibrary's is the foreign key check of library_items, which
// SQLite only runs when an update changes a library's key, and an upsert
// never does.
var userWideItemsToFix = map[string]bool{
	"UpsertLibrary": true,
}

// userWideItemIndex matches a plan step that finds items through an index
// led by user_id.
var userWideItemIndex = regexp.MustCompile(`USING (?:COVERING )?INDEX idx_library_items_user \(user_id=`)

// TestItemQueriesUseItemIndexes plans every query on a fresh database, as a
// new instance's first sync runs them, and checks that none finds item rows
// through a user-wide index.
func TestItemQueriesUseItemIndexes(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	queries := generatedQueries(t)
	if len(queries) < 100 {
		t.Fatalf("found %d generated queries, want them all", len(queries))
	}
	slice := regexp.MustCompile(`/\*SLICE:\w+\*/\?`)
	param := regexp.MustCompile(`\?(\d+)`)
	for name, sql := range queries {
		// A list of several values, as a page of item IDs is: with one,
		// SQLite plans an IN like an equality and hides a user-wide scan.
		sql = slice.ReplaceAllString(sql, "NULL, NULL, NULL")
		n := 0
		for _, m := range param.FindAllStringSubmatch(sql, -1) {
			if v, _ := strconv.Atoi(m[1]); v > n {
				n = v
			}
		}
		for _, step := range planSteps(t, s, sql, make([]any, n)) {
			if userWideItemIndex.MatchString(step) && !userWideItemsToFix[name] {
				t.Errorf("%s: %s; find one item's rows by item_id (see migration 0042)", name, step)
			}
		}
	}
}

// planSteps returns the steps of sql's query plan.
func planSteps(t *testing.T, s *Store, sql string, args []any) []string {
	t.Helper()
	rows, err := s.db.QueryContext(context.Background(), "EXPLAIN QUERY PLAN "+sql, args...)
	if err != nil {
		t.Fatalf("plan %s: %v", sql, err)
	}
	defer func() { _ = rows.Close() }()
	var steps []string
	for rows.Next() {
		var id, parent, unused int
		var step string
		if err := rows.Scan(&id, &parent, &unused, &step); err != nil {
			t.Fatal(err)
		}
		steps = append(steps, step)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return steps
}

// generatedQueries returns the SQL of every sqlc query, by name.
func generatedQueries(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("internal", "db", "*.sql.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	fset := token.NewFileSet()
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			sql, err := strconv.Unquote(lit.Value)
			if err != nil || !strings.HasPrefix(sql, "-- name: ") {
				return true
			}
			name := strings.Fields(strings.TrimPrefix(sql, "-- name: "))[0]
			out[name] = sql
			return true
		})
	}
	return out
}

// Loading a library's vectors walks its items by details row, the order
// the vectors are stored in, and never sorts them: a sort copies every
// vector, 300 MB for 200,000 films, through a temporary b-tree.
func TestVectorsLoadInStoredOrder(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	steps := planSteps(t, s, generatedQueries(t)["ListLibraryEmbeddings"], make([]any, 3))
	plan := strings.Join(steps, "\n")
	if !strings.Contains(plan, "SCAN i USING INDEX idx_library_items_details") || strings.Contains(plan, "TEMP B-TREE") {
		t.Errorf("ListLibraryEmbeddings plan:\n%s\nwant a walk of idx_library_items_details and no sort", plan)
	}
}

// The write transactions that end a sync reach items by key. A scan of the
// library there held the writer for seconds at 200,000 films, so the scan
// for unseen items runs on a read connection instead (FinishLibrarySync).
func TestEndOfSyncWritesNeverScanTheLibrary(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	queries := generatedQueries(t)
	for name, want := range map[string]string{
		"SoftDeleteUnseenItems": "(id=?)",
		"InsertCollectionItems": "(library_id=? AND rating_key=?)",
	} {
		sql := queries[name]
		if sql == "" {
			t.Errorf("no generated query named %s", name)
			continue
		}
		plan := strings.Join(planSteps(t, s, sql, make([]any, strings.Count(sql, "?"))), "\n")
		if !strings.Contains(plan, want) || strings.Contains(plan, "SCAN library_items") || strings.Contains(plan, "SCAN i") {
			t.Errorf("%s plan:\n%s\nwant %q and no scan of the items", name, plan, want)
		}
	}
}

// selfJoinedJobHistory are queries that may search a user's whole job history
// more than once. ListConnectionSyncs does it twice for each Plex server, of
// which there are few; it never does it for each job.
var selfJoinedJobHistory = map[string]bool{
	"ListConnectionSyncs": true,
}

// userWideJobHistory matches a plan step that reads every job a user ever ran.
var userWideJobHistory = regexp.MustCompile(`USING INDEX idx_job_runs_user \(user_id=\?\)`)

// Job history is never deleted and grows with every sync, so a query that
// searches it again for each of its jobs costs the square of an instance's
// age: Home took seconds after 10,000 jobs.
func TestNoQueryComparesJobHistoryWithItself(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	seen := false
	for name, sql := range generatedQueries(t) {
		if !strings.Contains(sql, "job_runs") {
			continue
		}
		sql = strings.ReplaceAll(sql, "/*SLICE:types*/?", "NULL, NULL, NULL")
		plan := strings.Join(planSteps(t, s, sql, make([]any, strings.Count(sql, "?"))), "\n")
		n := len(userWideJobHistory.FindAllString(plan, -1))
		seen = seen || n > 0
		if n > 1 && !selfJoinedJobHistory[name] {
			t.Errorf("%s searches the user's job history %d times; read it once:\n%s", name, n, plan)
		}
	}
	if !seen {
		t.Error("no query reads a user's job history by idx_job_runs_user; the index was renamed or this test matches nothing")
	}
}
