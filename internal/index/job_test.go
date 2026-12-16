package index

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

var t0 = time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)

type env struct {
	st       *store.Store
	tn       *store.Tenant
	conn     store.PlexConnection
	cat      *catalog.Service
	svc      *Service
	runner   *jobs.Runner
	broker   *events.Broker
	settings *ai.Settings
	// connect connects a user to the fakeplex server and picks its
	// libraries.
	connect func(tn *store.Tenant, id string) store.PlexConnection

	mu sync.Mutex
	// texts counts the documents sent to the embedder.
	texts int
	// failAfter, when positive, fails embed calls once that many documents
	// were embedded.
	failAfter int
	// indexed lists the libraries AfterIndex was called for.
	indexed []string
	// afterIndexErr, when set, is what the next AfterIndex call returns.
	afterIndexErr error
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// setup connects a user to fakeplex serving the library fixture and wires
// sync and indexing on one runner, as the app does, with roles picked at
// fakellm. A failed attempt is retried once at once.
func setup(t *testing.T, roles map[string]string) *env {
	t.Helper()
	ctx := context.Background()
	var tick sync.Mutex
	now := t0
	clock := func() time.Time { tick.Lock(); defer tick.Unlock(); now = now.Add(time.Second); return now }
	// Chunks of 40 items, so the 125-film fixture is read in four.
	st := storetest.Open(t, filepath.Join(t.TempDir(), "m.db"), store.Options{Clock: clock, ItemChunk: 40})
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{st: st, broker: events.NewBroker()}
	if e.tn, err = st.Tenant(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	sealer, err := seal.New(make([]byte, seal.KeySize), zeros{})
	if err != nil {
		t.Fatal(err)
	}
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/library.json")
	if err != nil {
		t.Fatal(err)
	}
	plexSrv := httptest.NewServer(fakeplex.New(fx, fakeplex.Options{}))
	t.Cleanup(plexSrv.Close)
	e.connect = func(tn *store.Tenant, id string) store.PlexConnection {
		t.Helper()
		token, err := sealer.Seal([]byte(fx.Server.AccessToken), connections.ServerTokenAD(id))
		if err != nil {
			t.Fatal(err)
		}
		conn, err := tn.SavePlexConnection(ctx, store.PlexConnection{
			ID: id, MachineIdentifier: fx.Server.MachineIdentifier, Role: store.PlexRoleOwner,
			BaseURL: plexSrv.URL, EndpointKind: store.EndpointLocal, ServerTokenSealed: token, VerifiedAt: t0,
		})
		if err != nil {
			t.Fatal(err)
		}
		pickLibraries(t, tn, conn.ID, fx)
		return conn
	}
	e.conn = e.connect(e.tn, "conn-1")

	llmSrv := httptest.NewServer(fakellm.New(fakellm.Script{Models: []string{"fake-embed", "other-embed"}, EmbeddingDimensions: 8}))
	t.Cleanup(llmSrv.Close)
	if _, err := st.BootstrapAIProvider(ctx, store.AIProvider{
		ID: "prov-1", Type: ai.TypeOpenAICompatible, Name: "Fake", BaseURL: llmSrv.URL + "/v1",
	}, roles); err != nil {
		t.Fatal(err)
	}
	e.settings = &ai.Settings{Sealer: sealer, NewID: func() string { return "id" }, Usage: st, Clock: func() time.Time { return t0 }}

	e.runner = jobs.New(st, jobs.Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 2,
		Backoff: func(int) time.Duration { return 0 }, Events: e.broker,
	})
	e.svc = &Service{
		Store: st, Wake: e.runner.Wake, BatchSize: 4,
		Embedder: func(ctx context.Context) (ai.EmbedModel, error) {
			m, err := e.settings.RoleEmbedModel(ctx)
			if err != nil {
				return m, err
			}
			m.Embedder = counting{Embedder: m.Embedder, e: e}
			return m, nil
		},
		AfterIndex: func(_ context.Context, _ *store.Tenant, libraryID string) error {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.indexed = append(e.indexed, libraryID)
			err := e.afterIndexErr
			e.afterIndexErr = nil
			return err
		},
	}
	e.cat = &catalog.Service{
		Store: st, Sealer: sealer, AfterSync: e.svc.AfterSync,
		NewPMS: func(_, token string) (catalog.PMS, error) {
			return plex.NewPMSClient(plexSrv.URL, token, plex.Identity{ClientIdentifier: "test"}, &http.Client{})
		},
	}
	e.runner.Register(catalog.SyncJobType, e.cat.Sync)
	e.runner.Register(JobType, e.svc.Run)
	return e
}

// counting counts the documents embedded and fails on demand.
type counting struct {
	ai.Embedder
	e *env
}

var errEmbedDown = errors.New("embed host down")

func (c counting) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	c.e.mu.Lock()
	if c.e.failAfter > 0 && c.e.texts >= c.e.failAfter {
		c.e.mu.Unlock()
		return nil, errEmbedDown
	}
	c.e.texts += len(texts)
	c.e.mu.Unlock()
	return c.Embedder.Embed(ctx, texts)
}

func (e *env) sync(t *testing.T) {
	t.Helper()
	if _, _, err := e.cat.StartSync(context.Background(), e.tn, e.conn.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
}

func (e *env) drain(t *testing.T) {
	t.Helper()
	if _, err := e.runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *env) library(t *testing.T) store.Library {
	t.Helper()
	libs, err := e.tn.Libraries(context.Background())
	libs = movieLibraries(libs)
	if err != nil || len(libs) != 1 {
		t.Fatalf("Libraries = %v, %v", libs, err)
	}
	return libs[0]
}

// liveItems returns the library's items that are not soft-deleted.
func (e *env) liveItems(t *testing.T, libraryID string) []store.LibraryItem {
	t.Helper()
	items, err := e.tn.LibraryItems(context.Background(), libraryID)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(items, func(it store.LibraryItem) bool { return !it.DeletedAt.IsZero() })
}

// stale is how many live items have no vector for fingerprint.
func (e *env) stale(t *testing.T, libraryID, fingerprint string) int {
	t.Helper()
	ids, _, err := e.tn.StaleEmbeddingItems(context.Background(), libraryID, fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	return len(ids)
}

func (e *env) indexRuns(t *testing.T) []store.JobRun {
	t.Helper()
	runs, err := e.tn.JobRuns(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.JobRun
	for _, r := range runs {
		if r.Type == JobType {
			out = append(out, r)
		}
	}
	slices.Reverse(out)
	return out
}

func fakeFingerprint(model string) string { return Fingerprint(ai.TypeOpenAICompatible, model, 8) }

func TestSyncIndexesTheLibraryAndPublishesIt(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{ai.ModelRoleEmbed: "fake-embed"})
	sub := e.broker.Subscribe(e.tn.UserID())
	defer sub.Close()
	e.sync(t)

	lib := e.library(t)
	live := len(e.liveItems(t, lib.ID))
	runs := e.indexRuns(t)
	if len(runs) != 1 || runs[0].Status != store.JobSucceeded || string(runs[0].Payload) != lib.ID {
		t.Fatalf("index runs = %+v, want one succeeded run of the library", runs)
	}
	if runs[0].ProgressDone != int64(live) || runs[0].ProgressTotal != int64(live) {
		t.Errorf("progress = %d/%d, want %d/%d", runs[0].ProgressDone, runs[0].ProgressTotal, live, live)
	}
	idx, err := e.tn.ReadyEmbeddingIndex(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if idx.Fingerprint != fakeFingerprint("fake-embed") || idx.ItemsEmbedded != live {
		t.Errorf("ready index = %+v, want fake-embed with %d items", idx, live)
	}
	if n := e.stale(t, lib.ID, idx.Fingerprint); n != 0 {
		t.Errorf("%d items still stale after publish", n)
	}
	if !slices.Equal(e.indexed, []string{lib.ID}) {
		t.Errorf("AfterIndex libraries = %v, want [%s]", e.indexed, lib.ID)
	}

	// The user's stream saw the index job's progress, batch by batch.
	var progress []int64
	for done := false; !done; {
		select {
		case ev := <-sub.Events():
			if j, ok := ev.(events.Job); ok && j.ID == runs[0].ID && j.Status == string(store.JobRunning) {
				progress = append(progress, j.ProgressDone)
			}
		default:
			done = true
		}
	}
	if len(progress) < 3 || progress[len(progress)-1] != int64(live) {
		t.Errorf("index job progress events = %v, want batches up to %d", progress, live)
	}

	// A second sync with nothing changed embeds nothing and keeps the index.
	e.texts = 0
	e.sync(t)
	if e.texts > 1 {
		t.Errorf("unchanged resync embedded %d documents, want only the dimension probe", e.texts)
	}
	again, err := e.tn.ReadyEmbeddingIndex(ctx, lib.ID)
	if err != nil || again.Fingerprint != idx.Fingerprint || again.ItemsEmbedded != live {
		t.Errorf("ready index after resync = %+v, %v", again, err)
	}
	if len(e.indexed) != 1 {
		t.Errorf("AfterIndex libraries = %v, want only the first publish", e.indexed)
	}
}

// A second user of the same server links to the details the first user's
// index embedded, so their index publishes without embedding anything, and
// a film whose details then change is embedded once for both.
func TestASecondUserOfTheServerEmbedsNothing(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{ai.ModelRoleEmbed: "fake-embed"})
	// The second user, a member, gets every library on, so the first user
	// turns on the TV library too.
	tv, err := e.tn.SaveLibrary(ctx, e.conn.ID, "2", "TV Shows", "show", true)
	if err != nil {
		t.Fatal(err)
	}
	e.sync(t)
	lib := e.library(t)
	live, shows := len(e.liveItems(t, lib.ID)), len(e.liveItems(t, tv.ID))
	if e.texts != 2+live+shows {
		t.Fatalf("the first user's indexes embedded %d documents, want two probes, %d films and %d shows", e.texts, live, shows)
	}

	u, err := e.st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-b", Role: store.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	conn := e.connect(other, "conn-2")
	e.texts = 0
	if _, _, err := e.cat.StartSync(ctx, other, conn.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if e.texts != 2 {
		t.Errorf("the second user's indexes embedded %d documents, want only a dimension probe each", e.texts)
	}
	libs, err := other.Libraries(ctx)
	libs = movieLibraries(libs)
	if err != nil || len(libs) != 1 {
		t.Fatalf("Libraries = %v, %v", libs, err)
	}
	ready, err := other.ReadyEmbeddingIndex(ctx, libs[0].ID)
	if err != nil || ready.ItemsEmbedded != live || ready.ItemsTotal != live {
		t.Fatalf("the second user's ready index = %+v, %v; want all %d films", ready, err, live)
	}
	embs, err := other.Embeddings(ctx, libs[0].ID, ready.Fingerprint)
	if err != nil || len(embs) != live {
		t.Errorf("the second user searches %d vectors, %v; want %d", len(embs), err, live)
	}

	// A new poster moves nothing; a new summary is embedded once, by
	// whoever indexes first.
	items := e.liveItems(t, lib.ID)
	resync := func(tn *store.Tenant, libraryID, syncID string) {
		t.Helper()
		seen := make([]store.CatalogItem, len(items))
		for i, it := range items {
			seen[i] = it.CatalogItem
		}
		seen[0].Thumb += "/new"
		seen[1].Summary += " Restored."
		if _, err := tn.SaveLibraryItems(ctx, libraryID, syncID, seen); err != nil {
			t.Fatal(err)
		}
		if _, err := tn.FinishLibrarySync(ctx, libraryID, syncID, time.Time{}, nil); err != nil {
			t.Fatal(err)
		}
		if _, _, err := e.svc.Start(ctx, tn, libraryID); err != nil {
			t.Fatal(err)
		}
		e.drain(t)
	}
	e.texts = 0
	resync(e.tn, lib.ID, "sync-x")
	if e.texts != 2 {
		t.Errorf("the first user's index embedded %d documents, want the probe and the changed film", e.texts)
	}
	e.texts = 0
	resync(other, libs[0].ID, "sync-y")
	if e.texts != 1 {
		t.Errorf("the second user's index embedded %d documents, want only the probe", e.texts)
	}
}

func TestNoEmbedModelMeansNoIndexJob(t *testing.T) {
	e := setup(t, map[string]string{ai.ModelRoleChat: "fake-embed"})
	e.sync(t)
	if runs := e.indexRuns(t); len(runs) != 0 {
		t.Errorf("index runs = %+v, want none without an embed model", runs)
	}
	if _, err := e.tn.ReadyEmbeddingIndex(context.Background(), e.library(t).ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("ReadyEmbeddingIndex = %v, want ErrNotFound", err)
	}
}

func TestAFailedRunKeepsTheReadyIndexAndTheNextContinues(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{ai.ModelRoleEmbed: "fake-embed"})
	e.sync(t)
	lib := e.library(t)
	first, err := e.tn.ReadyEmbeddingIndex(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	live := len(e.liveItems(t, lib.ID))

	// Switch the embed model; the host dies after two batches of every
	// attempt, so the run fails.
	admin, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.SetAIRoleModel(ctx, store.AIRoleModel{Role: ai.ModelRoleEmbed, ProviderID: "prov-1", Model: "other-embed"}); err != nil {
		t.Fatal(err)
	}
	e.texts = 0
	e.failAfter = 1 + 2*e.svc.BatchSize // the probe, then two batches
	if _, _, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	runs := e.indexRuns(t)
	if last := runs[len(runs)-1]; last.Status != store.JobFailed {
		t.Fatalf("run after model switch = %+v, want failed", last)
	}
	ready, err := e.tn.ReadyEmbeddingIndex(ctx, lib.ID)
	if err != nil || ready.ID != first.ID || ready.Fingerprint != fakeFingerprint("fake-embed") {
		t.Fatalf("ready index after failed run = %+v, %v; want the first index kept", ready, err)
	}
	newFP := fakeFingerprint("other-embed")
	saved := live - e.stale(t, lib.ID, newFP)
	if saved != 2*e.svc.BatchSize {
		t.Errorf("failed run saved %d embeddings, want two batches (%d)", saved, 2*e.svc.BatchSize)
	}

	// The next run embeds only what is left, then publishes the new model.
	e.texts = 0
	e.failAfter = 0
	if _, _, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if want := 1 + live - saved; e.texts != want {
		t.Errorf("continuing run embedded %d documents, want %d (probe and the rest)", e.texts, want)
	}
	ready, err = e.tn.ReadyEmbeddingIndex(ctx, lib.ID)
	if err != nil || ready.Fingerprint != newFP {
		t.Errorf("ready index = %+v, %v; want other-embed", ready, err)
	}
}

func TestSoftDeletedItemsLeaveTheIndex(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{ai.ModelRoleEmbed: "fake-embed"})
	e.sync(t)
	lib := e.library(t)
	items := e.liveItems(t, lib.ID)

	// A sync that no longer sees the first item soft-deletes it.
	var seen []store.CatalogItem
	for _, it := range items[1:] {
		seen = append(seen, it.CatalogItem)
	}
	if _, err := e.tn.SaveLibraryItems(ctx, lib.ID, "sync-x", seen); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tn.FinishLibrarySync(ctx, lib.ID, "sync-x", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)

	idx, err := e.tn.ReadyEmbeddingIndex(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	embs, err := e.tn.Embeddings(ctx, lib.ID, idx.Fingerprint)
	if err != nil || len(embs) != len(items)-1 {
		t.Fatalf("Embeddings = %d, %v; want every item but the deleted one", len(embs), err)
	}
	if slices.ContainsFunc(embs, func(em store.ItemEmbedding) bool { return em.ItemID == items[0].ID }) {
		t.Error("the deleted item is still searched")
	}
	// Seen again, it has to be embedded again: its vector was dropped.
	if _, err := e.tn.SaveLibraryItems(ctx, lib.ID, "sync-y", []store.CatalogItem{items[0].CatalogItem}); err != nil {
		t.Fatal(err)
	}
	if n := e.stale(t, lib.ID, idx.Fingerprint); n != 1 {
		t.Errorf("%d items to embed once the deleted item is back, want it alone", n)
	}
}

func TestAFailedAfterIndexIsRetried(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{ai.ModelRoleEmbed: "fake-embed"})
	e.afterIndexErr = errors.New("database busy")
	e.sync(t)

	lib := e.library(t)
	// The first attempt published and failed in AfterIndex; the retry sees
	// the index it published and calls AfterIndex again.
	if !slices.Equal(e.indexed, []string{lib.ID, lib.ID}) {
		t.Errorf("AfterIndex libraries = %v, want the library twice", e.indexed)
	}
	runs := e.indexRuns(t)
	if len(runs) != 1 || runs[0].Status != store.JobSucceeded || runs[0].Attempts != 2 {
		t.Errorf("index runs = %+v, want one that succeeded on its second attempt", runs)
	}
	if _, err := e.tn.ReadyEmbeddingIndex(ctx, lib.ID); err != nil {
		t.Errorf("ReadyEmbeddingIndex = %v", err)
	}

	// A later sync's index is not the first.
	e.sync(t)
	if len(e.indexed) != 2 {
		t.Errorf("AfterIndex libraries after a later sync = %v, want no new call", e.indexed)
	}
}

func TestADisabledLibraryIsNotIndexed(t *testing.T) {
	ctx := context.Background()
	e := setup(t, map[string]string{ai.ModelRoleEmbed: "fake-embed"})
	e.sync(t)
	lib := e.library(t)
	if runs := e.indexRuns(t); len(runs) != 1 {
		t.Fatalf("index runs after the first sync = %+v, want one", runs)
	}

	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetLibraryEnabled(ctx, lib.ID, false); err != nil {
		t.Fatal(err)
	}
	e.sync(t)
	if runs := e.indexRuns(t); len(runs) != 1 {
		t.Errorf("index runs after syncing a disabled library = %+v, want still one", runs)
	}

	// A run queued before the library was turned off embeds nothing.
	e.texts = 0
	if _, _, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	runs := e.indexRuns(t)
	if len(runs) != 2 || runs[1].Status != store.JobSucceeded || e.texts != 0 {
		t.Errorf("index run of a disabled library = %+v with %d documents embedded, want succeeded with none", runs, e.texts)
	}
}

// Chat works in TV libraries too, so a sync of one indexes its shows, and
// the first ready index hands it to AfterIndex as a film library's does.
func TestATVLibraryIsIndexedByItsShows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := setup(t, map[string]string{ai.ModelRoleEmbed: "fake-embed"})
	tv, err := e.tn.SaveLibrary(ctx, e.conn.ID, "2", "TV Shows", "show", true)
	if err != nil {
		t.Fatal(err)
	}
	e.sync(t)
	if items := e.liveItems(t, tv.ID); len(items) != 3 {
		t.Fatalf("TV library has %d shows after a sync, want 3", len(items))
	}
	var tvRuns []store.JobRun
	for _, r := range e.indexRuns(t) {
		if string(r.Payload) == tv.ID {
			tvRuns = append(tvRuns, r)
		}
	}
	if len(tvRuns) != 1 || tvRuns[0].Status != store.JobSucceeded {
		t.Fatalf("TV library's index runs = %+v, want one that succeeded", tvRuns)
	}
	idx, err := e.tn.ReadyEmbeddingIndex(ctx, tv.ID)
	if err != nil || idx.ItemsTotal != 3 || idx.ItemsEmbedded != 3 {
		t.Errorf("TV library's ready index = %+v, %v; want one of its 3 shows", idx, err)
	}
	if !slices.Contains(e.indexed, tv.ID) {
		t.Errorf("AfterIndex ran for %v, want the TV library among them", e.indexed)
	}
}

// movieLibraries leaves out the fixture's TV library.
func movieLibraries(libs []store.Library) []store.Library {
	return slices.DeleteFunc(libs, func(l store.Library) bool { return l.MediaType != "movie" })
}

// pickLibraries turns on the fixture's movie libraries before the first
// sync, as an admin does in setup: an admin's libraries start off.
func pickLibraries(t *testing.T, tn *store.Tenant, connectionID string, fx fakeplex.Fixture) {
	t.Helper()
	for _, sec := range fx.Sections {
		if sec.Type != "movie" {
			continue
		}
		if _, err := tn.SaveLibrary(context.Background(), connectionID, sec.Key, sec.Title, "movie", true); err != nil {
			t.Fatal(err)
		}
	}
}

// An index that is already running may have read the library before the
// sync finished, so the sync queues another behind it; one still waiting
// will read what the sync wrote, so it stands in.
func TestASyncQueuesAnIndexBehindARunningOne(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := setup(t, map[string]string{ai.ModelRoleEmbed: "fake-embed"})
	e.sync(t)
	lib := e.library(t)
	if runs := e.indexRuns(t); len(runs) != 1 || runs[0].Status != store.JobSucceeded {
		t.Fatalf("index runs after the first sync = %+v, want one finished", runs)
	}

	// An index asked for by hand starts; a sync finishes while it runs.
	first, started, err := e.svc.Start(ctx, e.tn, lib.ID)
	if err != nil || !started {
		t.Fatalf("Start = %+v, %v, %v", first, started, err)
	}
	if run, ok, err := e.st.ReceiveJobFrom(ctx, store.JobQueue(JobType)); err != nil || !ok || run.ID != first.ID {
		t.Fatalf("ReceiveJobFrom = %+v, %v, %v; want the index running", run, ok, err)
	}
	if err := e.svc.AfterSync(ctx, e.tn, e.conn.ID, e.libraryIDs(t)); err != nil {
		t.Fatal(err)
	}
	queued := 0
	for _, run := range e.indexRuns(t) {
		if run.Status == store.JobQueued {
			queued++
		}
	}
	if queued != 1 {
		t.Fatalf("%d indexes wait behind the running one after a sync, want 1", queued)
	}
	// A second sync finds that one still waiting and queues no third.
	if err := e.svc.AfterSync(ctx, e.tn, e.conn.ID, e.libraryIDs(t)); err != nil {
		t.Fatal(err)
	}
	if runs := e.indexRuns(t); len(runs) != 3 {
		t.Errorf("index runs after a second sync = %d, want 3 (one finished, one running, one waiting)", len(runs))
	}
	// Asking by hand still answers with the one at work.
	if again, started, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil || started || again.ID != first.ID {
		t.Errorf("Start while one runs = %+v, %v, %v; want the running one", again, started, err)
	}
}

// libraryIDs returns the IDs of the connection's libraries, as a sync of
// the whole server hands them to AfterSync.
func (e *env) libraryIDs(t *testing.T) []string {
	t.Helper()
	libs, err := e.tn.Libraries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, l := range libs {
		if l.ConnectionID == e.conn.ID {
			ids = append(ids, l.ID)
		}
	}
	return ids
}
