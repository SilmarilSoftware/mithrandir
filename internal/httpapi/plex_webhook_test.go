package httpapi

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// rotateWebhook makes a new webhook secret as the admin and returns its path.
func (e *authEnv) rotateWebhook(t *testing.T, admin reviewer) string {
	t.Helper()
	status, body := e.review(t, admin.s, "POST", "/api/v1/admin/plex-webhook/rotate", nil)
	path, _ := body["path"].(string)
	if status != http.StatusOK || !strings.HasPrefix(path, plexWebhookPrefix) {
		t.Fatalf("rotate = %d %v", status, body)
	}
	return path
}

// sendWebhook posts event for the fake Plex's movie section to path, as
// Plex does, and returns the status.
func (e *authEnv) sendWebhook(t *testing.T, path, event string) int {
	t.Helper()
	resp, err := e.plex.SendWebhook(context.Background(), http.DefaultClient, e.srv.URL+path, event, "1")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// postWebhook posts body with contentType to path and returns the status.
func (e *authEnv) postWebhook(t *testing.T, path, contentType, body string) int {
	t.Helper()
	resp, err := http.Post(e.srv.URL+path, contentType, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// payloadForm is multipart form data with payload as its payload field.
func payloadForm(t *testing.T, payload string) (string, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	if err := mw.WriteField("payload", payload); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()
	return mw.FormDataContentType(), b.String()
}

// queuedSyncs counts the user's library sync runs waiting to run.
func queuedSyncs(t *testing.T, tn *store.Tenant) []store.JobRun {
	t.Helper()
	all, err := tn.JobRuns(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.JobRun
	for _, r := range all {
		if r.Type == catalog.SyncLibraryJobType && r.Status == store.JobQueued {
			out = append(out, r)
		}
	}
	return out
}

// drainSyncs runs every queued sync, and the new-media jobs they queue.
func (e *authEnv) drainSyncs(t *testing.T) {
	t.Helper()
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(catalog.SyncJobType, e.catalog.Sync)
	runner.Register(catalog.SyncLibraryJobType, e.catalog.SyncLibrary)
	runner.Register(outputs.NewMediaJobType, e.outputs.NewMedia)
	if _, err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestPlexWebhookQueuesASyncOfTheLibrary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	admin := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	path := e.rotateWebhook(t, admin)

	if status := e.sendWebhook(t, path, catalog.EventLibraryNew); status != http.StatusOK {
		t.Fatalf("library.new = %d, want 200", status)
	}
	runs := queuedSyncs(t, admin.tn)
	if len(runs) != 1 || string(runs[0].Payload) != admin.libraryID || !runs[0].Scheduled {
		t.Fatalf("queued syncs = %+v, want one automatic sync of the library alone", runs)
	}
	first := runs[0]
	_, body := e.review(t, admin.s, "GET", "/api/v1/admin/plex-webhook", nil)
	if body["path"] != path || body["lastEventAt"] != t0.Format(time.RFC3339) {
		t.Errorf("GET webhook = %v, want its path and the event's time", body)
	}

	// The waiting sync will read whatever Plex adds next, so another event
	// queues none.
	e.sendWebhook(t, path, catalog.EventLibraryNew)
	if runs := queuedSyncs(t, admin.tn); len(runs) != 1 || runs[0].ID != first.ID {
		t.Errorf("queued syncs while one waits = %+v, want only %s", runs, first.ID)
	}

	// Once it runs it may have read the library already, so the next event
	// queues a sync behind it.
	if got, ok, err := e.st.ReceiveJobFrom(ctx, store.JobQueue(catalog.SyncLibraryJobType)); err != nil || !ok || got.ID != first.ID {
		t.Fatalf("ReceiveJobFrom = %+v, %v, %v; want the queued sync", got, ok, err)
	}
	e.sendWebhook(t, path, catalog.EventLibraryNew)
	if runs := queuedSyncs(t, admin.tn); len(runs) != 1 || runs[0].ID == first.ID || !runs[0].Scheduled {
		t.Errorf("queued syncs while one runs = %+v, want a new one behind it", runs)
	}
}

// Every movie of a burst syncs, however soon after the last sync Plex
// announces it.
func TestPlexWebhookSyncsEachMovieOfABurst(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	path := e.rotateWebhook(t, admin)

	for i, title := range []string{"The Phantom Carriage", "Häxan", "Nosferatu"} {
		e.advance(10 * time.Second)
		movie := fakeplex.Movie{GUID: fmt.Sprintf("plex://movie/fake-burst-%d", i), Title: title, Year: 1921 + i}
		if _, err := e.plex.AddMovie("1", movie); err != nil {
			t.Fatal(err)
		}
		if status := e.sendWebhook(t, path, catalog.EventLibraryNew); status != http.StatusOK {
			t.Fatalf("library.new for %s = %d", title, status)
		}
		e.drainSyncs(t)
		if !slices.Contains(slices.Collect(maps.Values(titlesOf(t, admin))), title) {
			t.Errorf("after its webhook, %s is not in the library", title)
		}
	}
}

func TestPlexWebhookSecret(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	member := e.newReviewer(t, "plex-friend", "fake-friend-token")

	if status := e.sendWebhook(t, plexWebhookPrefix+"anything", catalog.EventLibraryNew); status != http.StatusNotFound {
		t.Errorf("webhook before any secret = %d, want 404", status)
	}
	if _, body := e.review(t, admin.s, "GET", "/api/v1/admin/plex-webhook", nil); body["path"] != nil || body["lastEventAt"] != nil {
		t.Errorf("GET webhook before any secret = %v, want nulls", body)
	}
	for _, rq := range [][2]string{{"GET", "/api/v1/admin/plex-webhook"}, {"POST", "/api/v1/admin/plex-webhook/rotate"}} {
		if status, _ := e.review(t, member.s, rq[0], rq[1], nil); status != http.StatusNotFound {
			t.Errorf("member %s %s = %d, want 404", rq[0], rq[1], status)
		}
	}

	old := e.rotateWebhook(t, admin)
	path := e.rotateWebhook(t, admin)
	if path == old || len(strings.TrimPrefix(path, plexWebhookPrefix)) != 43 {
		t.Fatalf("rotated path = %q (old %q), want a new 32-byte secret", path, old)
	}
	for _, wrong := range []string{old, path + "x", plexWebhookPrefix + "x"} {
		if status := e.sendWebhook(t, wrong, catalog.EventLibraryNew); status != http.StatusNotFound {
			t.Errorf("webhook with a wrong secret = %d, want 404", status)
		}
	}
	// A wrong secret is 404 before the body is looked at.
	if status := e.postWebhook(t, old, "application/json", "{}"); status != http.StatusNotFound {
		t.Errorf("malformed webhook with a wrong secret = %d, want 404", status)
	}
	if runs := queuedSyncs(t, admin.tn); len(runs) != 0 {
		t.Errorf("queued syncs = %+v, want none", runs)
	}
	sealed, err := e.st.PlexWebhook(context.Background())
	if err != nil || bytes.Contains(sealed.SecretSealed, []byte(strings.TrimPrefix(path, plexWebhookPrefix))) {
		t.Errorf("stored webhook = %v, want the secret sealed", err)
	}
}

func TestPlexWebhookIgnoresOtherEvents(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	path := e.rotateWebhook(t, admin)
	cases := map[string]func() int{
		"media.play": func() int { return e.sendWebhook(t, path, "media.play") },
		"unknown section": func() int {
			ct, body := payloadForm(t, `{"event":"library.new","Server":{"uuid":"`+ownedServer+`"},"Metadata":{"librarySectionID":9}}`)
			return e.postWebhook(t, path, ct, body)
		},
		"unknown server": func() int {
			ct, body := payloadForm(t, `{"event":"library.new","Server":{"uuid":"someone-else"},"Metadata":{"librarySectionID":1}}`)
			return e.postWebhook(t, path, ct, body)
		},
	}
	for name, send := range cases {
		if status := send(); status != http.StatusOK {
			t.Errorf("%s = %d, want 200", name, status)
		}
	}
	if runs := queuedSyncs(t, admin.tn); len(runs) != 0 {
		t.Errorf("queued syncs = %+v, want none", runs)
	}
	// A section ID sent as a string still counts.
	ct, body := payloadForm(t, `{"event":"library.new","Server":{"uuid":"`+ownedServer+`"},"Metadata":{"librarySectionID":"1"}}`)
	if status := e.postWebhook(t, path, ct, body); status != http.StatusOK {
		t.Fatalf("library.new with a string section = %d", status)
	}
	if runs := queuedSyncs(t, admin.tn); len(runs) != 1 {
		t.Errorf("queued syncs = %+v, want one", runs)
	}
}

func TestPlexWebhookRefusesMalformedBodies(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	path := e.rotateWebhook(t, admin)
	var noPayload bytes.Buffer
	mw := multipart.NewWriter(&noPayload)
	_ = mw.WriteField("other", "x")
	_ = mw.Close()
	form := func(p string) [2]string { ct, b := payloadForm(t, p); return [2]string{ct, b} }
	cases := map[string][2]string{
		"json body":       {"application/json", `{"event":"library.new"}`},
		"no boundary":     {"multipart/form-data", "x"},
		"no payload":      {mw.FormDataContentType(), noPayload.String()},
		"bad json":        form(`{"event":`),
		"no event":        form(`{"Server":{"uuid":"` + ownedServer + `"}}`),
		"no section":      form(`{"event":"library.new","Server":{"uuid":"` + ownedServer + `"}}`),
		"bad section":     form(`{"event":"library.new","Server":{"uuid":"` + ownedServer + `"},"Metadata":{"librarySectionID":"1/../2"}}`),
		"no server":       form(`{"event":"library.new","Metadata":{"librarySectionID":1}}`),
		"cut off":         {mw.FormDataContentType(), noPayload.String()[:20]},
		"payload too big": form(`{"event":"media.play","x":"` + strings.Repeat("a", maxWebhookPayload) + `"}`),
	}
	for name, c := range cases {
		if status := e.postWebhook(t, path, c[0], c[1]); status != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, status)
		}
	}
	if runs := queuedSyncs(t, admin.tn); len(runs) != 0 {
		t.Errorf("queued syncs = %+v, want none", runs)
	}
	if _, body := e.review(t, admin.s, "GET", "/api/v1/admin/plex-webhook", nil); body["lastEventAt"] != nil {
		t.Errorf("lastEventAt = %v, want none for malformed bodies", body["lastEventAt"])
	}
}

// syncBuffer is a log destination safe for the server's goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestPlexWebhookSecretNeverLogged(t *testing.T) {
	t.Parallel()
	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	e := newAuthEnvDeps(t, testOrigin, fx, func(d *Deps) { d.Logger = logger; d.PlexWebhook.Logger = logger })
	admin := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	path := e.rotateWebhook(t, admin)
	e.sendWebhook(t, path, catalog.EventLibraryNew)
	e.sendWebhook(t, path, "media.pause")
	e.postWebhook(t, path, "text/plain", "x")
	if queued := queuedSyncs(t, admin.tn); len(queued) != 1 {
		t.Fatalf("queued syncs = %+v, want one", queued)
	}
	if !strings.Contains(logs.String(), "plex webhook queued a sync") {
		t.Errorf("logs = %q, want the queued sync logged", logs.String())
	}
	if secret := strings.TrimPrefix(path, plexWebhookPrefix); strings.Contains(logs.String(), secret) {
		t.Errorf("logs hold the secret: %q", logs.String())
	}
	if got := redactPath(path); strings.Contains(got, strings.TrimPrefix(path, plexWebhookPrefix)) {
		t.Errorf("redactPath(path) = %q", got)
	}
}

func TestPlexWebhookSyncPutsTheNewFilmInItsRuleCollection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	admin := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	e.catalog.AfterNewItems = e.outputs.QueueNewMedia
	rule := e.applyCollectionOf(t, admin, "Silent horror", admin.items[0], admin.items[1])
	if _, err := admin.tn.SetAutoApply(ctx, rule.ID, true); err != nil {
		t.Fatal(err)
	}
	e.useCategorizeModel(t, pickStep("The Phantom Carriage", 1))
	path := e.rotateWebhook(t, admin)

	if _, err := e.plex.AddMovie("1", fakeplex.Movie{GUID: "plex://movie/fake-new", Title: "The Phantom Carriage", Year: 1921}); err != nil {
		t.Fatal(err)
	}
	if status := e.sendWebhook(t, path, catalog.EventLibraryNew); status != http.StatusOK {
		t.Fatalf("library.new = %d", status)
	}
	e.drainSyncs(t)

	var newFilm string
	for id, title := range titlesOf(t, admin) {
		if title == "The Phantom Carriage" {
			newFilm = id
		}
	}
	if newFilm == "" {
		t.Fatal("the sync did not read the new film")
	}
	want := ratingKeys(t, admin, admin.items[0], admin.items[1], newFilm)
	slices.Sort(want)
	if got := collectionKeys(t, e, admin, rule.RatingKey); !slices.Equal(got, want) {
		t.Errorf("rule collection in Plex = %v, want %v", got, want)
	}
}
