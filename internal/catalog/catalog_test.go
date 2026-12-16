package catalog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

type env struct {
	st      *store.Store
	tn      *store.Tenant
	svc     *Service
	runner  *jobs.Runner
	conn    store.PlexConnection
	fx      fakeplex.Fixture
	sealer  *seal.Sealer
	plexURL string     // the fake Plex the sync reads; a test may swap it
	now     *time.Time // the store's clock, t0 until a test moves it
}

// setup connects an admin to a fakeplex server serving the 125-movie
// library, with the library picked, and registers the sync on a runner with
// no backoff.
func setup(t *testing.T) *env {
	t.Helper()
	return setupAs(t, store.RoleAdmin, true)
}

// setupAs is setup for a user with the given role, with the fixture's
// libraries picked before the first sync or not.
func setupAs(t *testing.T, role store.Role, pick bool) *env {
	t.Helper()
	ctx := context.Background()
	now := t0
	st := storetest.Open(t, filepath.Join(t.TempDir(), "m.db"), store.Options{Clock: func() time.Time { return now }})
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Role: role})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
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
	e := &env{st: st, tn: tn, fx: fx, sealer: sealer, now: &now}
	e.serve(t, fx)
	token, err := sealer.Seal([]byte(fx.Server.AccessToken), connections.ServerTokenAD("conn-1"))
	if err != nil {
		t.Fatal(err)
	}
	e.conn, err = tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "conn-1", MachineIdentifier: fx.Server.MachineIdentifier, Role: store.PlexRoleOwner,
		BaseURL: e.plexURL, EndpointKind: store.EndpointLocal, ServerTokenSealed: token, VerifiedAt: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pick {
		pickLibraries(t, tn, e.conn.ID, fx)
	}
	e.svc = &Service{
		Store: st, Sealer: sealer, PageSize: 40,
		NewPMS: func(_, token string) (PMS, error) {
			return plex.NewPMSClient(e.plexURL, token, plex.Identity{ClientIdentifier: "test"}, &http.Client{})
		},
	}
	e.runner = jobs.New(st, jobs.Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1,
	})
	e.runner.Register(SyncJobType, e.svc.Sync)
	e.runner.Register(SyncLibraryJobType, e.svc.SyncLibrary)
	return e
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// serve points the sync at a fresh fake Plex serving fx.
func (e *env) serve(t *testing.T, fx fakeplex.Fixture) {
	srv := httptest.NewServer(fakeplex.New(fx, fakeplex.Options{}))
	t.Cleanup(srv.Close)
	e.plexURL = srv.URL
}

// sync starts a sync, drains the queue and returns the finished run.
func (e *env) sync(t *testing.T) store.JobRun {
	t.Helper()
	ctx := context.Background()
	run, started, err := e.svc.StartSync(ctx, e.tn, e.conn.ID)
	if err != nil || !started {
		t.Fatalf("StartSync = %v, %v", started, err)
	}
	if _, err := e.runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	run, err = e.tn.JobRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func (e *env) library(t *testing.T) (store.Library, []store.LibraryItem) {
	t.Helper()
	libs, err := e.tn.Libraries(context.Background())
	libs = movieLibraries(libs)
	if err != nil || len(libs) != 1 {
		t.Fatalf("Libraries = %v, %v, want the one movie section", libs, err)
	}
	items, err := e.tn.LibraryItems(context.Background(), libs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	return libs[0], items
}

// movieLibraries leaves out the fixture's TV library.
func movieLibraries(libs []store.Library) []store.Library {
	return slices.DeleteFunc(libs, func(l store.Library) bool { return l.MediaType != "movie" })
}

func live(items []store.LibraryItem) []store.LibraryItem {
	return slices.DeleteFunc(slices.Clone(items), func(it store.LibraryItem) bool { return !it.DeletedAt.IsZero() })
}

func TestSyncReadsMoviesAndCollections(t *testing.T) {
	e := setup(t)
	run := e.sync(t)
	if run.Status != store.JobSucceeded || run.ProgressDone != 125 || run.ProgressTotal != 125 {
		t.Fatalf("sync run = %+v, want succeeded with 125/125", run)
	}
	lib, items := e.library(t)
	if lib.SectionKey != "1" || lib.Title != "Movies" || lib.MediaType != "movie" || !lib.SyncedAt.Equal(t0) {
		t.Errorf("library = %+v", lib)
	}
	if len(items) != 125 || len(live(items)) != 125 {
		t.Fatalf("items = %d (%d live), want 125 live", len(items), len(live(items)))
	}
	i := slices.IndexFunc(items, func(it store.LibraryItem) bool { return it.RatingKey == "2000" })
	if got := items[i]; got.Title != "The Silent Harbor" || got.Year != 1950 || got.PlexGUID != "plex://movie/fake-2000" ||
		got.MediaType != "movie" || !slices.Equal(got.GUIDs, []string{"imdb://tt9002000", "tmdb://92000"}) ||
		!slices.Equal(got.Directors, []string{"Ada Fixture"}) || !slices.Equal(got.Genres, []string{"Drama"}) ||
		!slices.Equal(got.Cast, []string{"Fay Actor", "Ivo Support"}) {
		t.Errorf("item 2000 = %+v", got)
	}
	if got := items[i]; got.Studio != "Stubworks" || got.Summary != "A fixture summary of The Silent Harbor." ||
		!slices.Equal(got.Labels, []string{"Restored"}) {
		t.Errorf("item 2000 studio, labels, summary = %q, %q, %q", got.Studio, got.Labels, got.Summary)
	}
	if got := items[i].Duration; got != 88*time.Minute {
		t.Errorf("item 2000 runtime = %v, want 88m", got)
	}
	j := slices.IndexFunc(items, func(it store.LibraryItem) bool { return it.RatingKey == "2009" })
	if got := items[j]; got.Studio != "" || got.Summary != "" || got.Labels != nil || got.Duration != 0 {
		t.Errorf("item 2009 = %+v, want no studio, labels, summary or runtime", got)
	}
	cols, err := e.tn.PlexCollections(context.Background(), lib.ID)
	if err != nil || len(cols) != 2 {
		t.Fatalf("PlexCollections = %v, %v, want 2", cols, err)
	}
	if cols[1].Title != "Westerns" || !slices.Equal(cols[1].ItemRatingKeys, []string{"2004", "2012", "2020", "2028", "2036"}) {
		t.Errorf("Westerns = %+v", cols[1])
	}
}

// With show sections on, a sync records the TV section as a show library,
// off for an admin like any library, and once it is on reads each show
// once with its counts, its collections of shows, and the playlists that
// play its shows' episodes, an entry per episode.
func TestSyncReadsShowSections(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	// Binge plays Harbor Patrol's two episodes and a film; Night Shift
	// plays all of a show that lists only counts.
	e.fx.User.Playlists = append(e.fx.User.Playlists,
		fakeplex.Collection{RatingKey: "9103", Title: "Binge", Items: []string{"3000", "2001"}},
		fakeplex.Collection{RatingKey: "9104", Title: "Night Shift", Items: []string{"3010"}})
	e.serve(t, e.fx)
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 125 {
		t.Fatalf("first sync = %+v, want only the 125 movies read", run)
	}
	libs, err := e.tn.Libraries(ctx)
	i := slices.IndexFunc(libs, func(l store.Library) bool { return l.MediaType == "show" })
	if err != nil || len(libs) != 2 || i < 0 {
		t.Fatalf("Libraries = %+v, %v; want the movie and show libraries", libs, err)
	}
	tv := libs[i]
	if tv.Enabled || tv.SectionKey != "2" || tv.Title != "TV Shows" {
		t.Errorf("TV library = %+v; want section 2, off", tv)
	}
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetLibraryEnabled(ctx, tv.ID, true); err != nil {
		t.Fatal(err)
	}
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 128 {
		t.Fatalf("sync with the TV library on = %+v, want 125 movies and 3 shows read", run)
	}
	items, err := e.tn.LibraryItems(ctx, tv.ID)
	if err != nil || len(live(items)) != 3 {
		t.Fatalf("TV items = %+v, %v; want 3 shows", items, err)
	}
	j := slices.IndexFunc(items, func(it store.LibraryItem) bool { return it.RatingKey == "3010" })
	if got := items[j]; got.MediaType != "show" || got.Title != "Harbor Patrol: Night Shift" || got.Seasons != 7 || got.Episodes != 154 ||
		got.Studio != "Fixture Network" || len(got.Directors) != 0 || !slices.Equal(got.GUIDs, []string{"imdb://tt9003010", "tvdb://93010"}) {
		t.Errorf("show 3010 = %+v", got)
	}
	cols, err := e.tn.PlexCollections(ctx, tv.ID)
	if err != nil || len(cols) != 1 || cols[0].Subtype != "show" || !slices.Equal(cols[0].ItemRatingKeys, []string{"3000", "3010"}) {
		t.Errorf("TV collections = %+v, %v", cols, err)
	}
	pls, err := e.tn.PlexPlaylists(ctx, tv.ID)
	if err != nil {
		t.Fatal(err)
	}
	shows := map[string][]string{}
	for _, p := range pls {
		for _, en := range p.Entries {
			shows[p.Title] = append(shows[p.Title], en.RatingKey)
		}
	}
	if len(pls) != 2 || !slices.Equal(shows["Binge"], []string{"3000", "3000"}) || len(shows["Night Shift"]) != 154 || shows["Night Shift"][0] != "3010" {
		t.Errorf("TV playlists = %v, %v; want Binge with Harbor Patrol's 2 episodes and Night Shift's 154", shows, err)
	}
	movies, _ := e.library(t)
	if mpls, err := e.tn.PlexPlaylists(ctx, movies.ID); err != nil || !slices.ContainsFunc(mpls, func(p store.PlexPlaylist) bool { return p.Title == "Binge" }) {
		t.Errorf("movie playlists = %+v, %v; want Binge, which plays a film too", mpls, err)
	}

	// A webhook's sync of the TV library reads its shows alone.
	run, started, err := e.svc.StartLibrarySync(ctx, e.tn, tv.ID)
	if err != nil || !started {
		t.Fatalf("StartLibrarySync = %v, %v", started, err)
	}
	if _, err := e.runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if run, err = e.tn.JobRun(ctx, run.ID); err != nil || run.Status != store.JobSucceeded || run.ProgressTotal != 3 {
		t.Errorf("library sync = %+v, %v; want 3 shows read", run, err)
	}
}

func TestSyncRecordsSmartCollections(t *testing.T) {
	e := setup(t)
	e.fx.Sections[0].Collections[1].Smart = true
	e.serve(t, e.fx)
	if run := e.sync(t); run.Status != store.JobSucceeded {
		t.Fatalf("sync = %+v", run)
	}
	lib, _ := e.library(t)
	cols, err := e.tn.PlexCollections(context.Background(), lib.ID)
	if err != nil || len(cols) != 2 {
		t.Fatalf("PlexCollections = %v, %v, want 2", cols, err)
	}
	if cols[0].Title != "Ada Fixture Retrospective" || !cols[0].Smart || cols[1].Smart {
		t.Errorf("PlexCollections = %+v, want only Ada Fixture Retrospective smart", cols)
	}
}

func TestSyncMirrorsEachUsersOwnPlaylists(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if run := e.sync(t); run.Status != store.JobSucceeded {
		t.Fatalf("sync = %+v", run)
	}
	lib, _ := e.library(t)
	pls, err := e.tn.PlexPlaylists(ctx, lib.ID)
	if err != nil || len(pls) != 1 || pls[0].Title != "Owner Picks" || !slices.Equal(entryKeys(pls[0]), []string{"2001", "2002"}) {
		t.Fatalf("owner's playlists = %+v, %v, want Owner Picks with 2001 and 2002", pls, err)
	}
	ownerPicks := pls[0]

	// The friend syncs the same server with their own token and sees only
	// their own playlist.
	friend := e.fx.Members[0]
	u, err := e.st.CreateUser(ctx, store.NewUser{PlexUUID: friend.UUID, Role: store.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	ftn, err := e.st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	token, err := e.sealer.Seal([]byte(friend.ServerToken), connections.ServerTokenAD("conn-friend"))
	if err != nil {
		t.Fatal(err)
	}
	fconn, err := ftn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "conn-friend", MachineIdentifier: e.fx.Server.MachineIdentifier, Role: store.PlexRoleShared,
		BaseURL: e.plexURL, EndpointKind: store.EndpointLocal, ServerTokenSealed: token, VerifiedAt: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, started, err := e.svc.StartSync(ctx, ftn, fconn.ID)
	if err != nil || !started {
		t.Fatalf("StartSync = %v, %v", started, err)
	}
	if _, err := e.runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if run, _ = ftn.JobRun(ctx, run.ID); run.Status != store.JobSucceeded {
		t.Fatalf("friend's sync = %+v", run)
	}
	flibs, err := ftn.Libraries(ctx)
	flibs = movieLibraries(flibs)
	if err != nil || len(flibs) != 1 {
		t.Fatalf("friend's libraries = %+v, %v", flibs, err)
	}
	fpls, err := ftn.PlexPlaylists(ctx, flibs[0].ID)
	if err != nil || len(fpls) != 1 || fpls[0].Title != "Friend Night" || !slices.Equal(entryKeys(fpls[0]), []string{"2003"}) {
		t.Fatalf("friend's playlists = %+v, %v, want Friend Night with 2003", fpls, err)
	}
	if _, err := ftn.PlexPlaylist(ctx, ownerPicks.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("owner's playlist for the friend = %v, want ErrNotFound", err)
	}
	if _, err := e.tn.PlexPlaylist(ctx, fpls[0].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("friend's playlist for the owner = %v, want ErrNotFound", err)
	}

	// The owner deletes Owner Picks in Plex; the next sync drops it.
	fx := e.fx
	fx.User.Playlists = nil
	e.serve(t, fx)
	if run := e.sync(t); run.Status != store.JobSucceeded {
		t.Fatalf("resync = %+v", run)
	}
	if pls, err := e.tn.PlexPlaylists(ctx, lib.ID); err != nil || len(pls) != 0 {
		t.Errorf("owner's playlists after the delete = %+v, %v, want none", pls, err)
	}
	if fpls, _ := ftn.PlexPlaylists(ctx, flibs[0].ID); len(fpls) != 1 {
		t.Errorf("friend's playlists after the owner's resync = %+v, want Friend Night kept", fpls)
	}
}

func entryKeys(p store.PlexPlaylist) []string {
	out := make([]string, 0, len(p.Entries))
	for _, e := range p.Entries {
		out = append(out, e.RatingKey)
	}
	return out
}

func TestResyncSoftDeletesRemovedItems(t *testing.T) {
	e := setup(t)
	e.sync(t)

	// Plex loses three movies, one of them in a collection, and the
	// Westerns collection.
	fx := e.fx
	sec := fx.Sections[0]
	gone := []string{"2000", "2001", "2124"}
	sec.Movies = slices.DeleteFunc(slices.Clone(sec.Movies), func(m fakeplex.Movie) bool { return slices.Contains(gone, m.RatingKey) })
	sec.Collections = slices.DeleteFunc(slices.Clone(sec.Collections), func(c fakeplex.Collection) bool { return c.Title == "Westerns" })
	fx.Sections = append([]fakeplex.Section{sec}, fx.Sections[1:]...)
	e.serve(t, fx)

	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressDone != 122 {
		t.Fatalf("resync run = %+v, want succeeded with 122 read", run)
	}
	lib, items := e.library(t)
	if len(items) != 125 || len(live(items)) != 122 {
		t.Fatalf("items = %d (%d live), want 125 with 122 live", len(items), len(live(items)))
	}
	for _, it := range items {
		if slices.Contains(gone, it.RatingKey) == it.DeletedAt.IsZero() {
			t.Errorf("item %s deletedAt = %v", it.RatingKey, it.DeletedAt)
		}
	}
	cols, _ := e.tn.PlexCollections(context.Background(), lib.ID)
	if len(cols) != 1 || cols[0].Title != "Ada Fixture Retrospective" || !slices.Equal(cols[0].ItemRatingKeys, []string{"2005", "2120"}) {
		t.Errorf("collections after resync = %+v, want the retrospective without the removed movie", cols)
	}
}

func TestResyncUpdatesStudioLabelsAndSummary(t *testing.T) {
	e := setup(t)
	e.sync(t)

	// In Plex, 2000 changes studio, loses its labels and summary, and 2009
	// gains a label.
	fx := e.fx
	sec := fx.Sections[0]
	sec.Movies = slices.Clone(sec.Movies)
	for i, m := range sec.Movies {
		switch m.RatingKey {
		case "2000":
			m.Studio, m.Labels, m.Summary = "Harbor Pictures", nil, ""
		case "2009":
			m.Labels = []string{"Favorites"}
		}
		sec.Movies[i] = m
	}
	fx.Sections = append([]fakeplex.Section{sec}, fx.Sections[1:]...)
	e.serve(t, fx)

	if run := e.sync(t); run.Status != store.JobSucceeded {
		t.Fatalf("resync run = %+v", run)
	}
	_, items := e.library(t)
	for _, it := range items {
		switch it.RatingKey {
		case "2000":
			if it.Studio != "Harbor Pictures" || it.Labels != nil || it.Summary != "" {
				t.Errorf("item 2000 after resync = %+v", it)
			}
		case "2009":
			if !slices.Equal(it.Labels, []string{"Favorites"}) {
				t.Errorf("item 2009 labels after resync = %q", it.Labels)
			}
		}
	}
}

func TestOneActiveSyncPerConnection(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	first, started, err := e.svc.StartSync(ctx, e.tn, e.conn.ID)
	if err != nil || !started {
		t.Fatalf("StartSync = %v, %v", started, err)
	}
	again, started, err := e.svc.StartSync(ctx, e.tn, e.conn.ID)
	if err != nil || started || again.ID != first.ID {
		t.Errorf("second StartSync = %s, %v, %v, want the queued run %s", again.ID, started, err, first.ID)
	}
	if n, _ := e.runner.Drain(ctx); n != 1 {
		t.Errorf("Drain ran %d jobs, want 1", n)
	}
	if _, started, _ := e.svc.StartSync(ctx, e.tn, e.conn.ID); !started {
		t.Error("StartSync after the sync finished did not queue a new one")
	}

	if _, _, err := e.svc.StartSync(ctx, e.tn, "no-such-connection"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("StartSync of an unknown connection = %v, want ErrNotFound", err)
	}
	other, err := e.st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-b", Role: store.RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	otn, _ := e.st.Tenant(ctx, other.ID)
	if _, _, err := e.svc.StartSync(ctx, otn, e.conn.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("StartSync of another user's connection = %v, want ErrNotFound", err)
	}
}

func TestSyncFailureKeepsTheCatalog(t *testing.T) {
	e := setup(t)
	e.sync(t)
	fx := e.fx
	sec := fx.Sections[0]
	sec.Movies = sec.Movies[:10]
	fx.Sections = []fakeplex.Section{sec}
	fake := fakeplex.New(fx, fakeplex.Options{})
	fake.Fail("GET /library/sections/{key}/collections", fakeplex.Unavailable)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	e.plexURL = srv.URL

	if run := e.sync(t); run.Status != store.JobFailed {
		t.Fatalf("sync run = %+v, want failed", run)
	}
	_, items := e.library(t)
	if len(live(items)) != 125 {
		t.Errorf("live items after a failed sync = %d, want all 125 kept", len(live(items)))
	}
}

func TestSyncThatEndsEarlyKeepsTheCatalog(t *testing.T) {
	e := setup(t)
	e.sync(t)

	// Plex serves the first 40-movie page, then empty pages while still
	// reporting 125 movies.
	fake := fakeplex.New(e.fx, fakeplex.Options{})
	fake.Fail("GET /library/sections/{key}/all", fakeplex.EndPagingEarly)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	e.plexURL = srv.URL

	run := e.sync(t)
	if run.Status != store.JobFailed || !strings.Contains(run.Error, "read 40 of 125 movies") {
		t.Fatalf("sync run = %+v, want failed after reading 40 of 125 movies", run)
	}
	_, items := e.library(t)
	if len(items) != 125 || len(live(items)) != 125 {
		t.Errorf("items after a short sync = %d (%d live), want all 125 kept", len(items), len(live(items)))
	}
}

func TestSyncMarksARemovedSectionGoneAndRestoresIt(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.sync(t)
	lib, _ := e.library(t)

	// The movie section disappears from the server; the TV section stays.
	without := e.fx
	without.Sections = slices.DeleteFunc(slices.Clone(e.fx.Sections), func(s fakeplex.Section) bool { return s.Key == lib.SectionKey })
	e.serve(t, without)
	if run := e.sync(t); run.Status != store.JobSucceeded {
		t.Fatalf("sync without the section = %+v, want succeeded", run)
	}
	if libs, err := e.tn.Libraries(ctx); err != nil || len(movieLibraries(libs)) != 0 {
		t.Errorf("Libraries after the section went = %v, %v, want only the TV library", libs, err)
	}
	if _, err := e.tn.Library(ctx, lib.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Library of the gone section = %v, want ErrNotFound", err)
	}
	items, err := e.tn.LibraryItems(ctx, lib.ID)
	if err != nil || len(items) != 125 || len(live(items)) != 125 {
		t.Errorf("items of the gone library = %d (%d live), %v, want all 125 kept", len(items), len(live(items)), err)
	}

	// The section comes back on the next sync.
	e.serve(t, e.fx)
	if run := e.sync(t); run.Status != store.JobSucceeded {
		t.Fatalf("sync with the section back = %+v, want succeeded", run)
	}
	back, items := e.library(t)
	if back.ID != lib.ID || len(live(items)) != 125 {
		t.Errorf("library after the section came back = %+v with %d live items, want %s with 125", back, len(live(items)), lib.ID)
	}
}

// A library whose section Plex removed is not read while the sync reads
// another of the server's libraries: the sync succeeds and marks it gone.
func TestASyncPassesOverALibraryWhoseSectionWent(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	two := withSection(e.fx, "4", "Later", 1, 9100)
	e.serve(t, two)
	e.sync(t)
	libs, err := e.tn.Libraries(ctx)
	libs = movieLibraries(libs)
	if err != nil || len(libs) != 2 || libs[0].Title != "Later" || libs[1].Title != "Movies" {
		t.Fatalf("Libraries = %+v, %v, want Later and Movies", libs, err)
	}
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetLibraryEnabled(ctx, libs[0].ID, true); err != nil {
		t.Fatal(err)
	}

	// Plex removes Movies; Later stays.
	two.Sections = slices.DeleteFunc(slices.Clone(two.Sections), func(s fakeplex.Section) bool { return s.Key == "1" })
	e.serve(t, two)
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 1 {
		t.Fatalf("sync without Movies = %+v, want succeeded reading Later's 1 movie", run)
	}
	if _, err := e.tn.Library(ctx, libs[1].ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Library of the gone section = %v, want ErrNotFound", err)
	}
}

// withSection returns fx with one more movie section holding copies of the
// first n movies of its first section, under new rating keys.
func withSection(fx fakeplex.Fixture, key, title string, n int, firstKey int) fakeplex.Fixture {
	sec := fakeplex.Section{Key: key, Title: title, Type: "movie"}
	for i, m := range fx.Sections[0].Movies[:n] {
		m.RatingKey = strconv.Itoa(firstKey + i)
		m.GUID = "plex://movie/" + m.RatingKey
		sec.Movies = append(sec.Movies, m)
	}
	fx.Sections = append(slices.Clone(fx.Sections), sec)
	return fx
}

func TestAnAdminsLibrariesStartOffAndAMembersStartOn(t *testing.T) {
	for _, tc := range []struct {
		role         store.Role
		on           bool
		read, movies int64
	}{
		{role: store.RoleAdmin, on: false, read: 0, movies: 0},
		// A member's TV library starts on too, and its 3 shows are read.
		{role: store.RoleMember, on: true, read: 128, movies: 125},
	} {
		t.Run(string(tc.role), func(t *testing.T) {
			e := setupAs(t, tc.role, false)
			if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != tc.read {
				t.Fatalf("first sync = %+v, want succeeded reading %d movies", run, tc.read)
			}
			lib, items := e.library(t)
			if lib.Enabled != tc.on || lib.SyncedAt.IsZero() == tc.on || int64(len(items)) != tc.movies {
				t.Errorf("library = %+v with %d items, want enabled %v with %d items", lib, len(items), tc.on, tc.movies)
			}
		})
	}
}

func TestSyncReadsOnlyEnabledLibraries(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	byTitle := func() map[string]store.Library {
		t.Helper()
		libs, err := e.tn.Libraries(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]store.Library{}
		for _, l := range libs {
			out[l.Title] = l
		}
		return out
	}
	liveCount := func(lib store.Library) int {
		t.Helper()
		items, err := e.tn.LibraryItems(ctx, lib.ID)
		if err != nil {
			t.Fatal(err)
		}
		return len(live(items))
	}

	// The first sync reads the library the admin picked and lists the one
	// they did not, off and unread.
	two := withSection(e.fx, "3", "Silents", 2, 9000)
	e.serve(t, two)
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 125 {
		t.Fatalf("first sync = %+v, want succeeded with 125 movies", run)
	}
	if l := byTitle()["Silents"]; l.ID == "" || l.Enabled || !l.SyncedAt.IsZero() || liveCount(l) != 0 {
		t.Errorf("Silents after the first sync = %+v, want recorded, off, never synced, empty", l)
	}
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetLibraryEnabled(ctx, byTitle()["Silents"].ID, true); err != nil {
		t.Fatal(err)
	}
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 127 {
		t.Fatalf("sync with Silents on = %+v, want succeeded with 127 movies", run)
	}
	libs := byTitle()
	for _, title := range []string{"Movies", "Silents"} {
		if l := libs[title]; !l.Enabled || l.SyncedAt.IsZero() {
			t.Errorf("%s = %+v, want enabled and synced", title, l)
		}
	}

	// A section that appears later is recorded but waits to be turned on.
	three := withSection(two, "4", "Later", 1, 9100)
	e.serve(t, three)
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 127 {
		t.Fatalf("sync with a new section = %+v, want succeeded reading 127 movies", run)
	}
	later := byTitle()["Later"]
	if later.ID == "" || later.Enabled || !later.SyncedAt.IsZero() || liveCount(later) != 0 {
		t.Errorf("Later = %+v with %d items, want recorded, off, never synced, empty", later, liveCount(later))
	}

	// A library turned off keeps what it had: its movies are not read again.
	silents := libs["Silents"]
	if err := a.SetLibraryEnabled(ctx, silents.ID, false); err != nil {
		t.Fatal(err)
	}
	fewer := three
	fewer.Sections = slices.Clone(three.Sections)
	fewer.Sections[2].Movies = fewer.Sections[2].Movies[:1]
	e.serve(t, fewer)
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 125 {
		t.Fatalf("sync with Silents off = %+v, want succeeded reading 125 movies", run)
	}
	if n := liveCount(silents); n != 2 {
		t.Errorf("Silents live items while off = %d, want the 2 it had", n)
	}

	// Turned on, the next sync reads it.
	if err := a.SetLibraryEnabled(ctx, later.ID, true); err != nil {
		t.Fatal(err)
	}
	e.sync(t)
	if l := byTitle()["Later"]; !l.Enabled || l.SyncedAt.IsZero() || liveCount(l) != 1 {
		t.Errorf("Later after turning it on = %+v with %d items, want synced with 1", l, liveCount(l))
	}
}

// hookPMS calls onMovies before each movie page it reads.
type hookPMS struct {
	PMS
	onMovies func(sectionKey string)
}

func (h hookPMS) Movies(ctx context.Context, sectionKey string, start, size int) (plex.MoviePage, error) {
	h.onMovies(sectionKey)
	return h.PMS.Movies(ctx, sectionKey, start, size)
}

func TestALibraryTurnedOnDuringASyncIsReadByIt(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.sync(t)
	e.serve(t, withSection(e.fx, "4", "Later", 1, 9100))
	e.sync(t)
	libs, err := e.tn.Libraries(ctx)
	libs = movieLibraries(libs)
	if err != nil || len(libs) != 2 || libs[0].Title != "Later" || libs[0].Enabled {
		t.Fatalf("Libraries = %+v, %v, want Later off and Movies", libs, err)
	}
	later := libs[0]
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// The admin turns Later on while the sync reads Movies. Starting another
	// sync would return this running one, so this one reads Later too.
	newPMS := e.svc.NewPMS
	e.svc.NewPMS = func(baseURL, token string) (PMS, error) {
		pms, err := newPMS(baseURL, token)
		return hookPMS{PMS: pms, onMovies: func(key string) {
			if key == "1" {
				if err := a.SetLibraryEnabled(ctx, later.ID, true); err != nil {
					t.Error(err)
				}
			}
		}}, err
	}
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 126 {
		t.Fatalf("sync = %+v, want succeeded reading 126 movies", run)
	}
	got, err := e.tn.Library(ctx, later.ID)
	items, _ := e.tn.LibraryItems(ctx, later.ID)
	if err != nil || got.SyncedAt.IsZero() || len(live(items)) != 1 {
		t.Errorf("Later = %+v with %d items, %v, want synced with 1", got, len(live(items)), err)
	}
}

func TestAnOffLibraryThatComesBackIsListedAgain(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.sync(t)
	lib, _ := e.library(t)
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetLibraryEnabled(ctx, lib.ID, false); err != nil {
		t.Fatal(err)
	}
	without := e.fx
	without.Sections = slices.DeleteFunc(slices.Clone(e.fx.Sections), func(s fakeplex.Section) bool { return s.Key == lib.SectionKey })
	e.serve(t, without)
	e.sync(t)
	if _, err := e.tn.Library(ctx, lib.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Library of the gone section = %v, want ErrNotFound", err)
	}

	// The section comes back while the library is off: it is listed again,
	// still off, so an admin can turn it on.
	e.serve(t, e.fx)
	e.sync(t)
	if got, err := e.tn.Library(ctx, lib.ID); err != nil || got.Enabled {
		t.Errorf("Library after the section came back = %+v, %v, want it listed and off", got, err)
	}
}

// staleListPMS lists one more playlist than Plex still has, as when a
// playlist is deleted between the list and its items being read.
type staleListPMS struct{ *plex.PMSClient }

func (s staleListPMS) Playlists(ctx context.Context) ([]plex.Playlist, error) {
	pls, err := s.PMSClient.Playlists(ctx)
	return append(pls, plex.Playlist{RatingKey: "9999", Title: "Just deleted"}), err
}

func TestSyncSkipsAPlaylistDeletedWhileItIsRead(t *testing.T) {
	e := setup(t)
	newPMS := e.svc.NewPMS
	e.svc.NewPMS = func(baseURL, token string) (PMS, error) {
		pms, err := newPMS(baseURL, token)
		if err != nil {
			return nil, err
		}
		return staleListPMS{pms.(*plex.PMSClient)}, nil
	}
	if run := e.sync(t); run.Status != store.JobSucceeded {
		t.Fatalf("sync = %+v, want succeeded", run)
	}
	lib, _ := e.library(t)
	if pls, err := e.tn.PlexPlaylists(context.Background(), lib.ID); err != nil || len(pls) != 1 || pls[0].Title != "Owner Picks" {
		t.Errorf("playlists = %+v, %v, want Owner Picks only", pls, err)
	}
}

// A resync rewrites only the films whose details changed in Plex. The
// others keep their rows and are marked seen, so they stay live.
func TestResyncRewritesOnlyChangedItems(t *testing.T) {
	e := setup(t)
	type counts struct{ added, updated, removed int64 }
	var got []counts
	e.svc.Observe = func(added, updated, removed int64) { got = append(got, counts{added, updated, removed}) }
	e.sync(t)
	_, before := e.library(t)

	// In Plex, 2000 changes genre, 2009 gains an IMDb ID and 2001 is gone.
	fx := e.fx
	sec := fx.Sections[0]
	sec.Movies = slices.DeleteFunc(slices.Clone(sec.Movies), func(m fakeplex.Movie) bool { return m.RatingKey == "2001" })
	for i, m := range sec.Movies {
		switch m.RatingKey {
		case "2000":
			m.Genres = []string{"Mystery"}
		case "2009":
			m.GUIDs = append(slices.Clone(m.GUIDs), "imdb://tt9999999")
		}
		sec.Movies[i] = m
	}
	fx.Sections = append([]fakeplex.Section{sec}, fx.Sections[1:]...)
	e.serve(t, fx)
	e.sync(t)
	// A third sync finds nothing new and must still keep every film live.
	e.sync(t)

	want := []counts{{added: 125}, {updated: 2, removed: 1}, {}}
	if !slices.Equal(got, want) {
		t.Errorf("observed syncs = %+v, want %+v", got, want)
	}
	_, after := e.library(t)
	if len(after) != len(before) {
		t.Fatalf("items after = %d, want %d", len(after), len(before))
	}
	for i, it := range after {
		old := before[i]
		switch it.RatingKey {
		case "2000":
			if !slices.Equal(it.Genres, []string{"Mystery"}) || !it.DeletedAt.IsZero() {
				t.Errorf("item 2000 after resync = %+v, want genre Mystery", it)
			}
		case "2009":
			if !slices.Contains(it.GUIDs, "imdb://tt9999999") || len(it.GUIDs) != len(old.GUIDs)+1 {
				t.Errorf("item 2009 GUIDs after resync = %q, want the old ones and the new IMDb ID", it.GUIDs)
			}
		case "2001":
			if it.DeletedAt.IsZero() {
				t.Errorf("item 2001 after resync = %+v, want soft-deleted", it)
			}
		default:
			if !it.DeletedAt.IsZero() || !reflect.DeepEqual(it, old) {
				t.Errorf("unchanged item %s after resync = %+v, want %+v", it.RatingKey, it, old)
			}
		}
	}
}

func TestSyncsCountTheItemsTheyChange(t *testing.T) {
	e := setup(t)
	type counts struct{ added, updated, removed int64 }
	var got []counts
	e.svc.Observe = func(added, updated, removed int64) { got = append(got, counts{added, updated, removed}) }
	e.sync(t)

	fx := e.fx
	sec := fx.Sections[0]
	sec.Movies = slices.DeleteFunc(slices.Clone(sec.Movies), func(m fakeplex.Movie) bool { return m.RatingKey == "2000" })
	fx.Sections = append([]fakeplex.Section{sec}, fx.Sections[1:]...)
	e.serve(t, fx)
	e.sync(t)

	// Nothing about the other 124 changed, so the resync updated none.
	want := []counts{{added: 125}, {removed: 1}}
	if !slices.Equal(got, want) {
		t.Errorf("observed syncs = %+v, want %+v", got, want)
	}
}

func TestSyncHandsOnOnlyItemsItSawFirst(t *testing.T) {
	e := setup(t)
	type call struct {
		libraryID string
		titles    []string
	}
	var calls []call
	e.svc.AfterNewItems = func(ctx context.Context, tn *store.Tenant, libraryID string, ids []string) error {
		items, err := tn.LibraryItems(ctx, libraryID)
		if err != nil {
			return err
		}
		title := map[string]string{}
		for _, it := range items {
			title[it.ID] = it.Title
		}
		c := call{libraryID: libraryID}
		for _, id := range ids {
			c.titles = append(c.titles, title[id])
		}
		calls = append(calls, c)
		return nil
	}
	withMovies := func(movies []fakeplex.Movie) fakeplex.Fixture {
		fx := e.fx
		sec := fx.Sections[0]
		sec.Movies = movies
		fx.Sections = append([]fakeplex.Section{sec}, fx.Sections[1:]...)
		return fx
	}
	all := e.fx.Sections[0].Movies

	// The first sync sees every movie for the first time.
	e.sync(t)
	lib, _ := e.library(t)
	if len(calls) != 1 || calls[0].libraryID != lib.ID || len(calls[0].titles) != len(all) {
		t.Fatalf("first sync handed on %d calls, want one with all %d movies", len(calls), len(all))
	}

	// Nothing new: no call. A movie that leaves and comes back is not new.
	calls = nil
	e.sync(t)
	e.serve(t, withMovies(all[1:]))
	e.sync(t)
	e.serve(t, withMovies(all))
	e.sync(t)
	if len(calls) != 0 {
		t.Fatalf("syncs with nothing new handed on %+v, want nothing", calls)
	}

	// A movie Plex just added is new.
	added := all[0]
	added.RatingKey, added.GUID, added.Title = "9999", "plex://movie/fake-9999", "Brand New Film"
	e.serve(t, withMovies(append(slices.Clone(all), added)))
	if run := e.sync(t); run.Status != store.JobSucceeded {
		t.Fatalf("sync = %+v", run)
	}
	if len(calls) != 1 || !slices.Equal(calls[0].titles, []string{"Brand New Film"}) {
		t.Errorf("sync with a new movie handed on %+v, want only it", calls)
	}
}

func TestARetriedSyncStillHandsOnItsNewItems(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	// Retries run at once, so each RunNext is one attempt.
	e.runner = jobs.New(e.st, jobs.Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 3,
		Backoff: func(int) time.Duration { return 0 },
	})
	e.runner.Register(SyncJobType, e.svc.Sync)
	e.runner.Register(SyncLibraryJobType, e.svc.SyncLibrary)
	var handed [][]string // the titles of each AfterNewItems call
	failNext := false
	e.svc.AfterNewItems = func(ctx context.Context, tn *store.Tenant, libraryID string, ids []string) error {
		if failNext {
			failNext = false
			return errors.New("queue new media: database is locked")
		}
		items, err := tn.LibraryItems(ctx, libraryID)
		if err != nil {
			return err
		}
		title := map[string]string{}
		for _, it := range items {
			title[it.ID] = it.Title
		}
		var titles []string
		for _, id := range ids {
			titles = append(titles, title[id])
		}
		handed = append(handed, titles)
		return nil
	}
	all := e.fx.Sections[0].Movies

	// The first attempt saves every movie, then fails reading collections.
	fake := fakeplex.New(e.fx, fakeplex.Options{})
	fake.Fail("GET /library/sections/{key}/collections", fakeplex.Unavailable)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	e.plexURL = srv.URL
	run, _, err := e.svc.StartSync(ctx, e.tn, e.conn.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ran, err := e.runner.RunNext(ctx); err != nil || !ran {
		t.Fatalf("first attempt = %v, %v", ran, err)
	}
	if _, items := e.library(t); len(items) != len(all) || len(handed) != 0 {
		t.Fatalf("after the failed attempt: %d items saved, %d calls; want %d saved and none", len(items), len(handed), len(all))
	}
	// The retry finds them no longer new to the store, but new to this sync.
	fake.Fail("GET /library/sections/{key}/collections", fakeplex.None)
	if _, err := e.runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if run, err = e.tn.JobRun(ctx, run.ID); err != nil || run.Status != store.JobSucceeded || run.Attempts != 2 {
		t.Fatalf("sync = %+v, %v; want succeeded on the second attempt", run, err)
	}
	if len(handed) != 1 || len(handed[0]) != len(all) {
		t.Fatalf("retried first sync handed on %d calls, want one with all %d movies", len(handed), len(all))
	}

	// A retry after the new-media step itself failed still hands on the new
	// movie.
	handed = nil
	added := all[0]
	added.RatingKey, added.GUID, added.Title = "9999", "plex://movie/fake-9999", "Brand New Film"
	fx := e.fx
	sec := fx.Sections[0]
	sec.Movies = append(slices.Clone(all), added)
	fx.Sections = append([]fakeplex.Section{sec}, fx.Sections[1:]...)
	e.serve(t, fx)
	failNext = true
	if run := e.sync(t); run.Status != store.JobSucceeded || run.Attempts != 2 {
		t.Fatalf("sync = %+v, want succeeded on the second attempt", run)
	}
	if len(handed) != 1 || !slices.Equal(handed[0], []string{"Brand New Film"}) {
		t.Errorf("retried sync handed on %+v, want only Brand New Film", handed)
	}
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

// TestAMembersLaterLibrariesAreReadToo checks that a member, who cannot turn
// libraries on, gets every library of their server read: one a later sync
// finds, and one an older version left off for an admin who could never turn
// it on (issue #227).
func TestAMembersLaterLibrariesAreReadToo(t *testing.T) {
	ctx := context.Background()
	e := setupAs(t, store.RoleMember, false)
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 128 {
		t.Fatalf("first sync = %+v, want succeeded reading 125 movies and 3 shows", run)
	}
	lib, _ := e.library(t)
	// A library an older version recorded off: before this fix, a section
	// found after the first sync started off and stayed off.
	stuck, err := e.tn.SaveLibrary(ctx, lib.ConnectionID, "3", "Silents", "movie", false)
	if err != nil || stuck.Enabled {
		t.Fatalf("SaveLibrary off = %+v, %v", stuck, err)
	}
	e.serve(t, withSection(withSection(e.fx, "3", "Silents", 2, 9000), "4", "Later", 1, 9100))
	if run := e.sync(t); run.Status != store.JobSucceeded || run.ProgressTotal != 131 {
		t.Fatalf("second sync = %+v, want succeeded reading 128 movies and 3 shows", run)
	}
	libs, err := e.tn.Libraries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range libs {
		if !l.Enabled || l.SyncedAt.IsZero() {
			t.Errorf("%s = %+v, want on and synced", l.Title, l)
		}
	}
	if len(libs) != 4 {
		t.Errorf("libraries = %d, want 4: three of movies and one of shows", len(libs))
	}
}
