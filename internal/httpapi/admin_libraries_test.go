package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestAdminTurnsLibrariesOnAndOff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	admin := e.signInWithPlexTokenAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	if status, body := e.connect(t, admin, ownedServer); status != http.StatusOK {
		t.Fatalf("connect = %d %v", status, body)
	}
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Events: e.events})
	runner.Register(catalog.SyncJobType, e.catalog.Sync)
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}

	// An admin's first sync lists the library but leaves it off and unread.
	status, body := e.review(t, admin, "GET", "/api/v1/admin/libraries", nil)
	libs, _ := body["libraries"].([]any)
	if status != http.StatusOK || len(libs) != 1 {
		t.Fatalf("GET admin libraries = %d %v, want one library", status, body)
	}
	lib, _ := libs[0].(map[string]any)
	if lib["title"] != "Movies" || lib["enabled"] != false || lib["syncState"] != "never" || lib["itemCount"] != float64(0) {
		t.Errorf("library = %v, want Movies, off and never synced", lib)
	}
	id, _ := lib["id"].(string)
	path := "/api/v1/admin/libraries/" + id
	tn, err := e.st.Tenant(ctx, admin.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}

	// On: a sync of its server is queued, and it reads the library.
	status, body = e.review(t, admin, "PUT", path, map[string]any{"enabled": true})
	if status != http.StatusOK || body["enabled"] != true || body["syncState"] != "syncing" {
		t.Errorf("PUT enabled true = %d %v, want the library on and syncing", status, body)
	}
	run, err := tn.ActiveJobRun(ctx, catalog.SyncJobType, []byte(lib["connectionId"].(string)))
	if err != nil || run.Status != store.JobQueued {
		t.Errorf("sync after turning the library on = %+v, %v, want one queued", run, err)
	}
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	_, body = e.review(t, admin, "GET", "/api/v1/admin/libraries", nil)
	if libs, _ := body["libraries"].([]any); len(libs) != 1 || libs[0].(map[string]any)["syncState"] != "synced" {
		t.Errorf("GET admin libraries after the sync = %v, want the library synced", body)
	}

	// Off: no sync is queued, and the user's own list shows it off too.
	status, body = e.review(t, admin, "PUT", path, map[string]any{"enabled": false})
	if status != http.StatusOK || body["id"] != id || body["enabled"] != false || body["syncState"] != "synced" {
		t.Errorf("PUT enabled false = %d %v, want the library off", status, body)
	}
	_, body = e.review(t, admin, "GET", "/api/v1/libraries", nil)
	if libs, _ := body["libraries"].([]any); len(libs) != 1 || libs[0].(map[string]any)["enabled"] != false {
		t.Errorf("GET libraries = %v, want the library off", body)
	}
	if syncs, _ := body["syncs"].([]any); len(syncs) != 0 {
		t.Errorf("syncs after turning the library off = %v, want none", syncs)
	}

	if status, _ := e.review(t, admin, "PUT", "/api/v1/admin/libraries/no-such-library", map[string]any{"enabled": true}); status != http.StatusNotFound {
		t.Errorf("PUT unknown library = %d, want 404", status)
	}

	// Another admin's ID is 404, and so is the route for a member.
	other := e.signIn(t, "plex-other-admin", store.RoleAdmin)
	if status, _ := e.review(t, other, "PUT", path, map[string]any{"enabled": true}); status != http.StatusNotFound {
		t.Errorf("another admin PUT = %d, want 404", status)
	}
	if _, body := e.review(t, other, "GET", "/api/v1/admin/libraries", nil); len(body["libraries"].([]any)) != 0 {
		t.Errorf("another admin GET = %v, want no libraries", body)
	}
	member := e.signIn(t, "plex-member", store.RoleMember)
	for _, m := range []string{"GET", "PUT"} {
		p := "/api/v1/admin/libraries"
		var b any
		if m == "PUT" {
			p, b = path, map[string]any{"enabled": true}
		}
		if status, _ := e.review(t, member, m, p, b); status != http.StatusNotFound {
			t.Errorf("member %s %s = %d, want 404", m, p, status)
		}
	}
	if _, body := e.review(t, admin, "GET", "/api/v1/admin/libraries", nil); body["libraries"].([]any)[0].(map[string]any)["enabled"] != false {
		t.Errorf("library after others' attempts = %v, want still off", body)
	}
}

// A library turned on after a running sync has made its last check for
// libraries turned on, but before that sync ends, is still read: by a sync
// queued behind the running one.
func TestTurningALibraryOnAsASyncEndsStillSyncsIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnvWith(t, testOrigin, twoSections(t))
	admin := e.signInWithPlexTokenAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	if status, body := e.connect(t, admin, ownedServer); status != http.StatusOK {
		t.Fatalf("connect = %d %v", status, body)
	}
	var hold atomic.Bool
	ending, release := make(chan struct{}), make(chan struct{})
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Events: e.events})
	runner.Register(catalog.SyncJobType, func(ctx context.Context, j *jobs.Job) error {
		err := e.catalog.Sync(ctx, j)
		if hold.CompareAndSwap(true, false) {
			close(ending) // Sync has returned; the run is still running.
			<-release
		}
		return err
	})
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	_, body := e.review(t, admin, "GET", "/api/v1/admin/libraries", nil)
	libs := homeLibraries(t, body)
	movies, _ := libs["Movies"]["id"].(string)
	shorts, _ := libs["Shorts"]["id"].(string)
	if movies == "" || shorts == "" {
		t.Fatalf("admin libraries = %v, want Movies and Shorts", body)
	}

	if status, body := e.review(t, admin, "PUT", "/api/v1/admin/libraries/"+movies, map[string]any{"enabled": true}); status != http.StatusOK {
		t.Fatalf("turn Movies on = %d %v", status, body)
	}
	hold.Store(true)
	drained := make(chan error, 1)
	go func() { _, err := runner.Drain(ctx); drained <- err }()
	<-ending
	if status, body := e.review(t, admin, "PUT", "/api/v1/admin/libraries/"+shorts, map[string]any{"enabled": true}); status != http.StatusOK {
		t.Fatalf("turn Shorts on = %d %v", status, body)
	}
	close(release)
	if err := <-drained; err != nil {
		t.Fatal(err)
	}

	_, body = e.review(t, admin, "GET", "/api/v1/admin/libraries", nil)
	libs = homeLibraries(t, body)
	for _, title := range []string{"Movies", "Shorts"} {
		if l := libs[title]; l["enabled"] != true || l["syncState"] != "synced" {
			t.Errorf("%s = %v, want on and synced", title, l)
		}
	}
	if n := libs["Shorts"]["itemCount"]; n != float64(5) {
		t.Errorf("Shorts itemCount = %v, want 5", n)
	}
}
