package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// reviewer is a signed-in user with a synced library and one staged run
// holding a collection proposal and a playlist proposal.
type reviewer struct {
	s                    auth.Started
	tn                   *store.Tenant
	libraryID, runID     string
	collection, playlist string
	items                []string
}

func (e *authEnv) newReviewer(t *testing.T, plexUUID, accountToken string) reviewer {
	t.Helper()
	return e.newReviewerAs(t, plexUUID, accountToken, store.RoleMember)
}

// newReviewerAs is newReviewer for a user with the given Mithrandir role.
func (e *authEnv) newReviewerAs(t *testing.T, plexUUID, accountToken string, role store.Role) reviewer {
	t.Helper()
	ctx := context.Background()
	s, tn, libs := e.syncedUser(t, plexUUID, accountToken, role)
	// The reviewer works in the movie library, or in a TV fixture's only one.
	if movies := slices.DeleteFunc(slices.Clone(libs), func(l store.Library) bool { return l.MediaType != "movie" }); len(movies) > 0 {
		libs = movies
	}
	if len(libs) != 1 {
		t.Fatalf("Libraries = %v", libs)
	}
	stored, err := tn.LibraryItems(ctx, libs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	r := reviewer{s: s, tn: tn, libraryID: libs[0].ID}
	for _, it := range stored {
		r.items = append(r.items, it.ID)
	}
	run, err := tn.CreateProposalRun(ctx, r.libraryID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	r.runID = run.ID
	for target, id := range map[string]*string{"collection": &r.collection, "playlist": &r.playlist} {
		p, err := tn.CreateProposal(ctx, store.NewProposal{
			RunID: run.ID, Type: "series", Title: "A " + target, Target: target, ItemIDs: r.items[:2],
		})
		if err != nil {
			t.Fatal(err)
		}
		*id = p.ID
	}
	return r
}

// syncedUser signs a user in, connects them to the owned server and syncs
// it, returning their session, tenant and libraries.
func (e *authEnv) syncedUser(t *testing.T, plexUUID, accountToken string, role store.Role) (auth.Started, *store.Tenant, []store.Library) {
	t.Helper()
	ctx := context.Background()
	s := e.signInWithPlexTokenAs(t, plexUUID, accountToken, role)
	if status, body := e.connect(t, s, ownedServer); status != http.StatusOK {
		t.Fatalf("connect = %d %v", status, body)
	}
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Events: e.events})
	runner.Register(catalog.SyncJobType, e.catalog.Sync)
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if role == store.RoleAdmin {
		// An admin's libraries start off: turn them on, as setup does, and sync again.
		e.turnOnLibraries(t, tn)
		if _, err := runner.Drain(ctx); err != nil {
			t.Fatal(err)
		}
	}
	libs, err := tn.Libraries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return s, tn, libs
}

// turnOnLibraries turns on each of an admin's libraries and queues a sync
// of their servers.
func (e *authEnv) turnOnLibraries(t *testing.T, tn *store.Tenant) {
	t.Helper()
	ctx := context.Background()
	admin, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	libs, err := tn.Libraries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range libs {
		if err := admin.SetLibraryEnabled(ctx, l.ID, true); err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.catalog.StartSync(ctx, tn, l.ConnectionID); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *authEnv) review(t *testing.T, s auth.Started, method, path string, body any) (int, map[string]any) {
	t.Helper()
	rq := req{method: method, path: path, token: s.Token}
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rq.body = string(b)
	}
	if method != http.MethodGet {
		rq.origin, rq.csrf = testOrigin, s.CSRFToken
	}
	resp, out := e.do(t, rq)
	return resp.StatusCode, out
}

func proposalIDs(body map[string]any) []string {
	list, _ := body["proposals"].([]any)
	out := []string{}
	for _, p := range list {
		p, _ := p.(map[string]any)
		id, _ := p["id"].(string)
		out = append(out, id)
	}
	return out
}

func TestReviewProposals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/proposals/" + r.collection
	both := []string{r.collection, r.playlist}
	slices.Sort(both)

	lists := []struct {
		query string
		want  []string
	}{
		{"", both},
		{"?target=collection", []string{r.collection}},
		{"?state=staged&runId=" + r.runID, both},
		{"?state=approved", []string{}},
	}
	for _, tt := range lists {
		status, body := e.review(t, r.s, "GET", "/api/v1/libraries/"+r.libraryID+"/proposals"+tt.query, nil)
		got := proposalIDs(body)
		slices.Sort(got)
		if status != http.StatusOK || !slices.Equal(got, tt.want) {
			t.Errorf("list proposals%s = %d %v, want %v", tt.query, status, got, tt.want)
		}
	}
	status, run := e.review(t, r.s, "GET", "/api/v1/proposal-runs/"+r.runID, nil)
	if got := proposalIDs(run); status != http.StatusOK || run["source"] != "auto" || len(got) != 2 {
		t.Errorf("GET run = %d %v, want both proposals", status, run)
	}

	status, body := e.review(t, r.s, "GET", path, nil)
	if status != http.StatusOK || body["title"] != "A collection" || body["state"] != "staged" ||
		body["editable"] != true || body["itemCount"] != 2.0 || len(titles(body)) != 2 {
		t.Fatalf("GET proposal = %d %v", status, body)
	}

	// Rename and replace the items; a repeated item is kept once.
	edit := map[string]any{"title": "Renamed", "itemIds": []string{r.items[5], r.items[0], r.items[5]}}
	status, body = e.review(t, r.s, "PATCH", path, edit)
	if want := []string{titles(body)[0], titles(body)[1]}; status != http.StatusOK || body["title"] != "Renamed" ||
		len(titles(body)) != 2 || want[0] == want[1] {
		t.Errorf("PATCH proposal = %d %v, want renamed with two items", status, body)
	}
	if status, _ := e.review(t, r.s, "PATCH", path, map[string]any{"itemIds": []string{"no-such-item"}}); status != http.StatusUnprocessableEntity {
		t.Errorf("PATCH with an unknown item = %d, want 422", status)
	}
	if status, _ := e.review(t, r.s, "PATCH", path, map[string]any{"title": ""}); status != http.StatusUnprocessableEntity {
		t.Errorf("PATCH with an empty title = %d, want 422", status)
	}

	// Approve, reject and re-stage follow the lifecycle.
	moves := []struct {
		to     string
		status int
	}{
		{"approved", http.StatusOK},
		{"approved", http.StatusConflict},
		{"rejected", http.StatusOK},
		{"staged", http.StatusOK},
		{"approved", http.StatusOK},
		{"applying", http.StatusUnprocessableEntity},
	}
	for _, m := range moves {
		status, body := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": m.to})
		if status != m.status || (status == http.StatusOK && body["state"] != m.to) {
			t.Errorf("POST state %s = %d %v, want %d", m.to, status, body, m.status)
		}
	}

	// Once apply starts, the proposal cannot be edited or moved by review.
	if err := r.tn.SetProposalState(ctx, r.collection, "approved", "applying"); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.review(t, r.s, "PATCH", path, map[string]any{"title": "Late"}); status != http.StatusConflict {
		t.Errorf("PATCH while applying = %d, want 409", status)
	}
	if status, _ := e.review(t, r.s, "POST", path+"/state", map[string]any{"state": "staged"}); status != http.StatusConflict {
		t.Errorf("re-stage while applying = %d, want 409", status)
	}
	if _, body := e.review(t, r.s, "GET", path, nil); body["editable"] != false || body["title"] != "Renamed" {
		t.Errorf("GET while applying = %v, want not editable", body)
	}

	// Another user's IDs are 404 on every route.
	other := e.signInWithPlex(t, "plex-b")
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/v1/libraries/" + r.libraryID + "/proposals", nil},
		{"GET", "/api/v1/proposal-runs/" + r.runID, nil},
		{"GET", "/api/v1/proposals/" + r.playlist, nil},
		{"PATCH", "/api/v1/proposals/" + r.playlist, map[string]any{"title": "Mine"}},
		{"POST", "/api/v1/proposals/" + r.playlist + "/state", map[string]any{"state": "approved"}},
	} {
		if status, _ := e.review(t, other, c.method, c.path, c.body); status != http.StatusNotFound {
			t.Errorf("another user %s %s = %d, want 404", c.method, c.path, status)
		}
	}
}

func TestCollectionProposalsNeedTheServerOwner(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	// A friend the server is shared with: Plex reports them as shared, so
	// their collection proposal does not exist for them.
	r := e.newReviewer(t, "plex-friend", "fake-friend-token")
	list := "/api/v1/libraries/" + r.libraryID + "/proposals"

	for _, q := range []struct {
		query string
		want  []string
	}{
		{"", []string{r.playlist}},
		{"?target=collection", []string{}},
		{"?target=playlist", []string{r.playlist}},
	} {
		status, body := e.review(t, r.s, "GET", list+q.query, nil)
		if got := proposalIDs(body); status != http.StatusOK || !slices.Equal(got, q.want) {
			t.Errorf("shared user list%s = %d %v, want %v", q.query, status, got, q.want)
		}
	}
	if _, run := e.review(t, r.s, "GET", "/api/v1/proposal-runs/"+r.runID, nil); !slices.Equal(proposalIDs(run), []string{r.playlist}) {
		t.Errorf("shared user GET run = %v, want only the playlist", run)
	}
	col := "/api/v1/proposals/" + r.collection
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", col, nil},
		{"PATCH", col, map[string]any{"title": "Mine"}},
		{"POST", col + "/state", map[string]any{"state": "approved"}},
	} {
		if status, _ := e.review(t, r.s, c.method, c.path, c.body); status != http.StatusNotFound {
			t.Errorf("shared user %s %s = %d, want 404", c.method, c.path, status)
		}
	}
	if status, body := e.review(t, r.s, "POST", "/api/v1/proposals/"+r.playlist+"/state", map[string]any{"state": "approved"}); status != http.StatusOK {
		t.Errorf("shared user approves their playlist = %d %v, want 200", status, body)
	}
}
