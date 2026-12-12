package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

func TestAdminCompactsTheDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-a", store.RoleAdmin)
	storetest.LeaveFreePages(t, e.st, 2<<20)

	status, before := e.review(t, admin, "GET", "/api/v1/admin/database", nil)
	if status != http.StatusOK || before["freeBytes"].(float64) < 1<<20 || before["fileBytes"].(float64) <= before["freeBytes"].(float64) {
		t.Fatalf("GET database = %d %v, want at least 1 MB free", status, before)
	}

	status, body := e.review(t, admin, "POST", "/api/v1/admin/database/compact", nil)
	job, _ := body["job"].(map[string]any)
	if status != http.StatusAccepted || job["type"] != store.CompactJobType || job["status"] != "queued" {
		t.Fatalf("POST compact = %d %v, want a queued database.compact job", status, body)
	}
	if _, again := e.review(t, admin, "POST", "/api/v1/admin/database/compact", nil); again["job"].(map[string]any)["id"] != job["id"] {
		t.Errorf("a second POST queued %v, want the first job", again)
	}

	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(store.CompactJobType, func(ctx context.Context, _ *jobs.Job) error { return e.st.Compact(ctx) })
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if _, done := e.review(t, admin, "GET", "/api/v1/jobs/"+job["id"].(string), nil); done["job"].(map[string]any)["status"] != "succeeded" {
		t.Errorf("job after the run = %v, want succeeded", done)
	}
	if _, after := e.review(t, admin, "GET", "/api/v1/admin/database", nil); after["freeBytes"] != float64(0) ||
		after["fileBytes"].(float64) > before["fileBytes"].(float64)-before["freeBytes"].(float64) {
		t.Errorf("GET database after compacting = %v, want no free pages and a smaller file than %v", after, before)
	}
}

func TestDatabaseRoutesNeedASignedInAdmin(t *testing.T) {
	t.Parallel()
	// The admin route group answers first; the handlers check again.
	d := Deps{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	_, getErr := d.getDatabaseSpace(context.Background(), nil)
	_, postErr := d.compactDatabase(context.Background(), nil)
	for name, err := range map[string]error{"getDatabaseSpace": getErr, "compactDatabase": postErr} {
		var se huma.StatusError
		if !errors.As(err, &se) || se.GetStatus() != http.StatusUnauthorized {
			t.Errorf("%s with no one signed in = %v, want 401", name, err)
		}
	}
}
