package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// twoSections is the small fixture with a second movie section holding
// copies of its first five movies under new rating keys.
func twoSections(t *testing.T) fakeplex.Fixture {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	sec := fakeplex.Section{Key: "90", Title: "Shorts", Type: "movie"}
	for i, m := range fx.Sections[0].Movies[:5] {
		m.RatingKey = strconv.Itoa(9000 + i)
		m.GUID = "plex://movie/" + m.RatingKey
		sec.Movies = append(sec.Movies, m)
	}
	fx.Sections = append(slices.Clone(fx.Sections), sec)
	return fx
}

func homeLibraries(t *testing.T, body map[string]any) map[string]map[string]any {
	t.Helper()
	list, _ := body["libraries"].([]any)
	out := map[string]map[string]any{}
	for _, l := range list {
		l, _ := l.(map[string]any)
		title, _ := l["title"].(string)
		out[title] = l
	}
	return out
}

func TestHome(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	s := e.signInWithPlex(t, "plex-a")
	if status, body := e.connect(t, s, ownedServer); status != http.StatusOK {
		t.Fatalf("connect = %d %v", status, body)
	}
	home := func() (int, map[string]any, int64) {
		before := e.queries.Load()
		resp, body := e.do(t, req{method: "GET", path: "/api/v1/home", token: s.Token})
		return resp.StatusCode, body, e.queries.Load() - before
	}

	// Before the first sync there is nothing to show.
	home() // Let any first-request writes, such as a session touch, happen.
	status, body, emptyQueries := home()
	if libs, _ := body["libraries"].([]any); status != http.StatusOK || len(libs) != 0 || body["stagedProposals"] != 0.0 {
		t.Fatalf("GET home before sync = %d %v, want no libraries and nothing staged", status, body)
	}

	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Events: e.events})
	runner.Register(catalog.SyncJobType, e.catalog.Sync)
	runner.Register(categorize.JobType, func(context.Context, *jobs.Job) error { return nil })
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	libs, err := tn.LibrarySummaries(ctx)
	if err != nil || len(libs) != 2 {
		t.Fatalf("LibrarySummaries = %v, %v, want two", libs, err)
	}
	ids := map[string]string{}
	for _, l := range libs {
		ids[l.Title] = l.ID
	}

	// Movies: a finished categorization and three proposals, two staged.
	if _, err := tn.EnqueueJob(ctx, categorize.JobType, []byte(ids["Movies"])); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	items, err := tn.LibraryItems(ctx, ids["Movies"])
	if err != nil {
		t.Fatal(err)
	}
	run, err := tn.CreateProposalRun(ctx, ids["Movies"], "auto")
	if err != nil {
		t.Fatal(err)
	}
	var rejected string
	for _, target := range []string{"collection", "playlist", "playlist"} {
		p, err := tn.CreateProposal(ctx, store.NewProposal{
			RunID: run.ID, Type: "series", Title: "A " + target, Target: target, ItemIDs: []string{items[0].ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		rejected = p.ID
	}
	if err := tn.SetProposalState(ctx, rejected, "staged", "rejected"); err != nil {
		t.Fatal(err)
	}
	// Shorts: an index being built, two of five items embedded so far.
	indexJob, err := tn.EnqueueJob(ctx, index.JobType, []byte(ids["Shorts"]))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tn.StartEmbeddingIndex(ctx, ids["Shorts"], "fake-embed", 5, 2); err != nil {
		t.Fatal(err)
	}

	status, body, fullQueries := home()
	if status != http.StatusOK || body["stagedProposals"] != 2.0 {
		t.Fatalf("GET home = %d %v, want two staged proposals", status, body)
	}
	got := homeLibraries(t, body)
	movies, shorts := got["Movies"], got["Shorts"]
	if len(got) != 2 || movies == nil || shorts == nil {
		t.Fatalf("libraries = %v, want Movies and Shorts", got)
	}
	for _, l := range []map[string]any{movies, shorts} {
		if l["enabled"] != true || l["syncState"] != "synced" || l["syncedAt"] == nil || l["serverName"] != "Demo Plex Server" {
			t.Errorf("library %v = %v, want enabled and synced on Demo Plex Server", l["title"], l)
		}
	}
	if movies["itemCount"] != 20.0 || shorts["itemCount"] != 5.0 {
		t.Errorf("item counts = %v and %v, want 20 and 5", movies["itemCount"], shorts["itemCount"])
	}
	if movies["stagedProposals"] != 2.0 || shorts["stagedProposals"] != 0.0 {
		t.Errorf("staged = %v and %v, want 2 and 0", movies["stagedProposals"], shorts["stagedProposals"])
	}
	last, _ := movies["lastCategorize"].(map[string]any)
	if last["status"] != "succeeded" || last["jobId"] == "" || last["finishedAt"] == nil || last["trigger"] != "manual" || shorts["lastCategorize"] != nil {
		t.Errorf("lastCategorize = %v and %v, want Movies' succeeded run only", movies["lastCategorize"], shorts["lastCategorize"])
	}
	if idx, _ := movies["index"].(map[string]any); idx["state"] != "none" {
		t.Errorf("Movies index = %v, want none", idx)
	}
	if idx, _ := shorts["index"].(map[string]any); idx["state"] != "building" || idx["itemsEmbedded"] != 2.0 || idx["itemsTotal"] != 5.0 {
		t.Errorf("Shorts index = %v, want building with 2 of 5 embedded", idx)
	}
	movieJobs, _ := movies["jobs"].([]any)
	shortJobs, _ := shorts["jobs"].([]any)
	if job, _ := firstOf(shortJobs).(map[string]any); len(movieJobs) != 0 || len(shortJobs) != 1 ||
		job["id"] != indexJob.ID || job["status"] != "queued" {
		t.Errorf("jobs = %v and %v, want only Shorts' queued index job", movieJobs, shortJobs)
	}

	// Two libraries with jobs, runs, indexes and proposals cost the same
	// queries as none.
	if emptyQueries == 0 {
		t.Fatal("the store counted no queries")
	}
	if fullQueries != emptyQueries {
		t.Errorf("GET home ran %d queries with two libraries and %d with none, want the same", fullQueries, emptyQueries)
	}

	// A sync of the server shows on both of its libraries.
	sync, err := tn.EnqueueJob(ctx, catalog.SyncJobType, []byte(libs[0].ConnectionID))
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ = home()
	for title, l := range homeLibraries(t, body) {
		list, _ := l["jobs"].([]any)
		hasSync := slices.ContainsFunc(list, func(j any) bool { return j.(map[string]any)["id"] == sync.ID })
		if l["syncState"] != "syncing" || !hasSync {
			t.Errorf("%s while syncing = %v, want syncing with the sync job", title, l)
		}
	}

	// Another user sees none of it.
	other := e.signInWithPlex(t, "plex-b")
	resp, body := e.do(t, req{method: "GET", path: "/api/v1/home", token: other.Token})
	if libs, _ := body["libraries"].([]any); resp.StatusCode != http.StatusOK || len(libs) != 0 || body["stagedProposals"] != 0.0 {
		t.Errorf("another user GET home = %d %v, want nothing", resp.StatusCode, body)
	}
	if got := e.status(t, req{method: "GET", path: "/api/v1/home"}); got != http.StatusUnauthorized {
		t.Errorf("GET home signed out = %d, want 401", got)
	}
}

func TestHomeCountsCollectionProposalsOnlyForTheOwner(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	// Each has one staged collection proposal and one staged playlist
	// proposal; Plex reports the friend's server as shared.
	for _, c := range []struct {
		uuid, token string
		want        float64
	}{
		{"plex-a", fakeAccountToken, 2},
		{"plex-friend", "fake-friend-token", 1},
	} {
		r := e.newReviewer(t, c.uuid, c.token)
		_, body := e.review(t, r.s, "GET", "/api/v1/home", nil)
		lib, _ := firstOf(body["libraries"].([]any)).(map[string]any)
		if body["stagedProposals"] != c.want || lib["stagedProposals"] != c.want {
			t.Errorf("%s GET home = %v, want %v staged", c.uuid, body, c.want)
		}
	}
}

func firstOf(list []any) any {
	if len(list) == 0 {
		return nil
	}
	return list[0]
}

// The browser's types come from the OpenAPI document, so a home library must
// list the library fields it embeds.
func TestHomeSchemaListsLibraryFields(t *testing.T) {
	t.Parallel()
	b, err := OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	props := doc.Components.Schemas["HomeLibrary"].Properties
	for _, name := range []string{"id", "title", "enabled", "itemCount", "syncedAt", "syncState", "index"} {
		if _, ok := props[name]; !ok {
			t.Errorf("HomeLibrary schema has no %q property", name)
		}
	}
}

func TestHomeShowsTheSyncSchedule(t *testing.T) {
	t.Parallel()
	finished := time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC)
	h := store.Home{
		Connections: []store.PlexConnection{{ID: "c1", Name: "Basement"}, {ID: "c2", Name: "Attic"}},
		Libraries: []store.LibrarySummary{
			{ID: "l1", ConnectionID: "c1", Title: "Movies", Enabled: true, SyncedAt: finished},
			{ID: "l2", ConnectionID: "c2", Title: "Westerns", Enabled: true, SyncedAt: finished},
			{ID: "l3", ConnectionID: "c3", Title: "Never synced", Enabled: true},
		},
		ActiveJobs: []store.JobRun{{ID: "j3", Type: catalog.SyncJobType, Status: store.JobRunning, Payload: []byte("c3"), Scheduled: true}},
		LastFinished: []store.JobRun{
			{ID: "j1", Type: catalog.SyncJobType, Status: store.JobSucceeded, Payload: []byte("c1"), Scheduled: true, FinishedAt: finished},
			{ID: "j2", Type: catalog.SyncJobType, Status: store.JobFailed, Payload: []byte("c2"), FinishedAt: finished.Add(time.Hour)},
		},
	}
	libs := map[string]homeLibrary{}
	for _, l := range homeSummary(h, 6*time.Hour).Body.Libraries {
		libs[l.Title] = l
	}
	movies, westerns, never := libs["Movies"], libs["Westerns"], libs["Never synced"]
	if !movies.SyncedAutomatically || movies.NextSyncAt == nil || !movies.NextSyncAt.Equal(finished.Add(6*time.Hour)) {
		t.Errorf("Movies = automatic %v, next %v; want a scheduled sync and the next six hours after it", movies.SyncedAutomatically, movies.NextSyncAt)
	}
	if westerns.SyncedAutomatically || westerns.NextSyncAt == nil || !westerns.NextSyncAt.Equal(finished.Add(7*time.Hour)) {
		t.Errorf("Westerns = automatic %v, next %v; want a manual sync and the next six hours after it", westerns.SyncedAutomatically, westerns.NextSyncAt)
	}
	if never.NextSyncAt != nil || len(never.Jobs) != 1 || never.Jobs[0].Trigger != "schedule" {
		t.Errorf("Never synced = next %v, jobs %+v; want no next sync and its scheduled sync running", never.NextSyncAt, never.Jobs)
	}
	for _, l := range homeSummary(h, 0).Body.Libraries {
		if l.NextSyncAt != nil {
			t.Errorf("%s with the schedule off has next sync %v, want none", l.Title, l.NextSyncAt)
		}
	}
}
