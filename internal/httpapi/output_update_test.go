package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// drainUpdates runs every queued output update to the end, once each.
func (e *authEnv) drainUpdates(t *testing.T) {
	t.Helper()
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(outputs.UpdateJobType, e.outputs.Update)
	if _, err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// ratingKeys maps the reviewer's item IDs to their Plex rating keys.
func ratingKeys(t *testing.T, r reviewer, ids ...string) []string {
	t.Helper()
	stored, err := r.tn.LibraryItems(context.Background(), r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	keyOf := map[string]string{}
	for _, it := range stored {
		keyOf[it.ID] = it.RatingKey
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, keyOf[id])
	}
	return out
}

func (e *authEnv) writesSince(n int) []string {
	var out []string
	for _, w := range e.plex.Writes()[n:] {
		out = append(out, w.Method+" "+w.Path)
	}
	return out
}

// plexWritesToday returns the films Mithrandir added to and removed from
// Plex today, as Settings › Usage counts them for an admin.
func (e *authEnv) plexWritesToday(t *testing.T) [2]int64 {
	t.Helper()
	ctx := context.Background()
	s := e.signIn(t, "plex-usage-admin", store.RoleAdmin)
	tn, err := e.st.Tenant(ctx, s.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := a.Usage(ctx, store.UsageRange{Until: e.clock().Add(time.Hour), Bucket: 24 * time.Hour, Buckets: 1})
	if err != nil {
		t.Fatal(err)
	}
	return [2]int64{rep.Plex[store.PlexFilmsAdded][0], rep.Plex[store.PlexFilmsRemoved][0]}
}

func (e *authEnv) updateJob(t *testing.T, r reviewer, outputID string) store.JobRun {
	t.Helper()
	run, err := r.tn.LatestJobRun(context.Background(), outputs.UpdateJobType, []byte(outputID))
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestUpdateOutputWritesOnlyTheDifference(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID
	e.advance(time.Minute)

	// Keep items[0], drop items[1], add items[2].
	want := []string{r.items[0], r.items[2]}
	status, body := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": []string{r.items[0], r.items[2], r.items[2]}})
	if status != http.StatusAccepted || body["job"].(map[string]any)["type"] != "output.update" {
		t.Fatalf("PUT items = %d %v", status, body)
	}
	// A second edit waits for the first.
	if status, _ := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": r.items[:1]}); status != http.StatusConflict {
		t.Errorf("second PUT while queued = %d, want 409", status)
	}
	// Nothing is recorded before the job writes.
	if _, body := e.review(t, r.s, "GET", path, nil); !slices.Equal(idsOf(body["items"]), r.items[:2]) {
		t.Errorf("items before the job = %v", idsOf(body["items"]))
	}

	before := len(e.plex.Writes())
	e.drainUpdates(t)
	if run := e.updateJob(t, r, o.ID); run.Status != "succeeded" {
		t.Fatalf("update job = %+v", run)
	}
	keys := ratingKeys(t, r, r.items[1], r.items[2])
	wantWrites := []string{
		"DELETE /library/collections/" + o.RatingKey + "/items/" + keys[0],
		"PUT /library/collections/" + o.RatingKey + "/items",
	}
	if got := e.writesSince(before); !slices.Equal(got, wantWrites) {
		t.Errorf("Plex writes = %v, want %v", got, wantWrites)
	}
	inPlex, err := e.plexAs(t, r).CollectionItems(ctx, o.RatingKey)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range inPlex {
		got = append(got, m.RatingKey)
	}
	if wantKeys := ratingKeys(t, r, want...); !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(wantKeys))) {
		t.Errorf("Plex holds %v, want %v", got, wantKeys)
	}
	_, body = e.review(t, r.s, "GET", path, nil)
	if !slices.Equal(idsOf(body["items"]), want) || body["lastSyncedAt"] == nil {
		t.Errorf("detail after the update = %v", body)
	}
	if after, _ := r.tn.ManagedOutput(ctx, o.ID); !after.LastSyncedAt.After(o.LastSyncedAt) {
		t.Errorf("lastSyncedAt = %v, want after %v", after.LastSyncedAt, o.LastSyncedAt)
	}

	// The same list again changes nothing in Plex.
	if status, _ := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": want}); status != http.StatusAccepted {
		t.Fatal("PUT same items")
	}
	before = len(e.plex.Writes())
	e.drainUpdates(t)
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("Plex writes for no change = %v", got)
	}
	// Settings › Usage counts the films written: two when the collection
	// was made, then one added and one removed.
	if got, want := e.plexWritesToday(t), [2]int64{3, 1}; got != want {
		t.Errorf("films added and removed in Plex today = %v, want %v", got, want)
	}

	// Films from elsewhere are refused.
	if status, _ := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": []string{"nope"}}); status != http.StatusUnprocessableEntity {
		t.Errorf("PUT unknown item = %d, want 422", status)
	}
}

func TestFailedOutputUpdateKeepsTheRecordedItems(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID

	// Someone deletes the collection in Plex.
	if err := e.plexWriter(t, r).DeleteCollection(ctx, o.RatingKey); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.review(t, r.s, "PUT", path+"/items", map[string]any{"itemIds": r.items[:1]}); status != http.StatusAccepted {
		t.Fatal("PUT items")
	}
	e.drainUpdates(t)
	run := e.updateJob(t, r, o.ID)
	if run.Status != "failed" || !strings.Contains(run.Error, "no longer in Plex") {
		t.Errorf("update job = %+v, want failed because Plex lost it", run)
	}
	if _, body := e.review(t, r.s, "GET", path, nil); !slices.Equal(idsOf(body["items"]), r.items[:2]) {
		t.Errorf("items after a failed update = %v, want unchanged", idsOf(body["items"]))
	}
}

func TestOutputUpdateFollowsTheUsersRole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID + "/items"
	edit := map[string]any{"itemIds": r.items[:1]}

	other := e.signInWithPlex(t, "plex-b")
	if status, _ := e.review(t, other, "PUT", path, edit); status != http.StatusNotFound {
		t.Errorf("another user PUT = %d, want 404", status)
	}

	// Queued as the owner, but Plex stops reporting them as the owner
	// before the job runs: nothing is written.
	if status, _ := e.review(t, r.s, "PUT", path, edit); status != http.StatusAccepted {
		t.Fatal("PUT items")
	}
	conns, err := r.tn.PlexConnections(ctx)
	if err != nil || len(conns) != 1 {
		t.Fatalf("PlexConnections = %v, %v", conns, err)
	}
	conns[0].Role = store.PlexRoleShared
	if _, err := r.tn.SavePlexConnection(ctx, conns[0]); err != nil {
		t.Fatal(err)
	}
	before := len(e.plex.Writes())
	e.drainUpdates(t)
	if run := e.updateJob(t, r, o.ID); run.Status != "failed" || !strings.Contains(run.Error, "server_owner_required") {
		t.Errorf("update job = %+v, want server_owner_required", run)
	}
	if got := e.writesSince(before); len(got) != 0 {
		t.Errorf("Plex writes = %v, want none", got)
	}
	if status, _ := e.review(t, r.s, "PUT", path, edit); status != http.StatusNotFound {
		t.Errorf("shared user PUT on a collection = %d, want 404", status)
	}
}

func TestUpdatePlaylistUsesTheUsersOwnPlaylist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	pw := e.plexAs(t, r)
	pl, err := pw.CreatePlaylist(ctx, "A playlist", ratingKeys(t, r, r.items[:2]...))
	if err != nil {
		t.Fatal(err)
	}
	o := recordPlaylist(t, r, pl.RatingKey)

	want := []string{r.items[1], r.items[2]}
	if status, body := e.review(t, r.s, "PUT", "/api/v1/outputs/"+o.ID+"/items", map[string]any{"itemIds": want}); status != http.StatusAccepted {
		t.Fatalf("PUT items = %d %v", status, body)
	}
	e.drainUpdates(t)
	if run := e.updateJob(t, r, o.ID); run.Status != "succeeded" {
		t.Fatalf("update job = %+v", run)
	}
	entries, err := pw.PlaylistItems(ctx, pl.RatingKey)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, en := range entries {
		got = append(got, en.Movie.RatingKey)
	}
	if wantKeys := ratingKeys(t, r, want...); !slices.Equal(got, wantKeys) {
		t.Errorf("playlist holds %v, want %v", got, wantKeys)
	}
	if _, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); !slices.Equal(idsOf(body["items"]), want) {
		t.Errorf("recorded items = %v, want %v", idsOf(body["items"]), want)
	}
}

func TestConcurrentOutputEditsCannotReplaceAQueuedOne(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	o := e.applyCollection(t, r)
	path := "/api/v1/outputs/" + o.ID + "/items"

	edits := [][]string{r.items[:1], r.items[1:2], r.items[2:3], {r.items[0], r.items[2]}}
	statuses := make([]int, len(edits))
	var wg sync.WaitGroup
	for i, items := range edits {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], _ = e.review(t, r.s, "PUT", path, map[string]any{"itemIds": items})
		}()
	}
	wg.Wait()
	var won []string
	for i, status := range statuses {
		switch status {
		case http.StatusAccepted:
			if won != nil {
				t.Fatalf("two edits were accepted: %v", statuses)
			}
			won = edits[i]
		case http.StatusConflict:
		default:
			t.Fatalf("PUT %d = %d", i, status)
		}
	}
	if won == nil {
		t.Fatalf("no edit was accepted: %v", statuses)
	}
	e.drainUpdates(t)
	if _, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+o.ID, nil); !slices.Equal(idsOf(body["items"]), won) {
		t.Errorf("recorded items = %v, want the accepted edit %v", idsOf(body["items"]), won)
	}
}
