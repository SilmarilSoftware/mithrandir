package catalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// syncLibrary starts a library sync, drains the queue and returns the
// finished run.
func (e *env) syncLibrary(t *testing.T, libraryID string) store.JobRun {
	t.Helper()
	ctx := context.Background()
	run, started, err := e.svc.StartLibrarySync(ctx, e.tn, libraryID)
	if err != nil || !started {
		t.Fatalf("StartLibrarySync = %v, %v", started, err)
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

func TestALibrarySyncReadsOnlyItsLibrary(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	two := withSection(e.fx, "3", "Silents", 2, 9000)
	e.serve(t, two)
	e.sync(t)
	byTitle := map[string]store.Library{}
	libs, err := e.tn.Libraries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range libs {
		byTitle[l.Title] = l
	}
	movies, silents := byTitle["Movies"], byTitle["Silents"]
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetLibraryEnabled(ctx, silents.ID, true); err != nil {
		t.Fatal(err)
	}
	e.sync(t)

	var after [][]string
	var handed []string
	e.svc.AfterSync = func(_ context.Context, _ *store.Tenant, connectionID string, libraryIDs []string) error {
		if connectionID != e.conn.ID {
			t.Errorf("AfterSync for connection %s, want %s", connectionID, e.conn.ID)
		}
		after = append(after, libraryIDs)
		return nil
	}
	e.svc.AfterNewItems = func(_ context.Context, _ *store.Tenant, libraryID string, ids []string) error {
		handed = append(handed, libraryID)
		if len(ids) != 1 {
			t.Errorf("new items = %v, want the one new film", ids)
		}
		return nil
	}
	var read []string
	newPMS := e.svc.NewPMS
	e.svc.NewPMS = func(baseURL, token string) (PMS, error) {
		pms, err := newPMS(baseURL, token)
		return hookPMS{PMS: pms, onMovies: func(key string) { read = append(read, key) }}, err
	}

	// Plex gains a film in Movies and loses one in Silents. A sync of Movies
	// reads Movies alone, so Silents keeps both films until the next full sync.
	changed := two
	changed.Sections = slices.Clone(two.Sections)
	added := changed.Sections[0].Movies[0]
	added.RatingKey, added.GUID, added.Title = "9999", "plex://movie/fake-9999", "Brand New Film"
	changed.Sections[0].Movies = append(slices.Clone(changed.Sections[0].Movies), added)
	last := len(changed.Sections) - 1 // Silents
	changed.Sections[last].Movies = changed.Sections[last].Movies[:1]
	e.serve(t, changed)
	run := e.syncLibrary(t, movies.ID)
	if run.Status != store.JobSucceeded || !run.Scheduled || run.ProgressTotal != 126 {
		t.Fatalf("library sync = %+v, want an automatic run that read 126 movies", run)
	}
	if slices.ContainsFunc(read, func(k string) bool { return k != movies.SectionKey }) {
		t.Errorf("read sections %v, want only %s", read, movies.SectionKey)
	}
	if len(after) != 1 || !slices.Equal(after[0], []string{movies.ID}) || !slices.Equal(handed, []string{movies.ID}) {
		t.Errorf("AfterSync got %v and AfterNewItems %v, want Movies alone", after, handed)
	}
	for _, c := range []struct {
		lib  store.Library
		want int
	}{{movies, 126}, {silents, 2}} {
		items, err := e.tn.LibraryItems(ctx, c.lib.ID)
		if err != nil || len(live(items)) != c.want {
			t.Errorf("%s has %d live items, %v; want %d", c.lib.Title, len(live(items)), err, c.want)
		}
	}

	// A library turned off, or whose section Plex no longer lists, is left
	// to the next full sync: nothing is read, and nothing is marked gone.
	read, after = nil, nil
	if err := a.SetLibraryEnabled(ctx, movies.ID, false); err != nil {
		t.Fatal(err)
	}
	if run := e.syncLibrary(t, movies.ID); run.Status != store.JobSucceeded {
		t.Errorf("sync of a library turned off = %+v, want succeeded", run)
	}
	gone := changed
	gone.Sections = changed.Sections[:last]
	e.serve(t, gone)
	if run := e.syncLibrary(t, silents.ID); run.Status != store.JobSucceeded {
		t.Errorf("sync of a section Plex no longer lists = %+v, want succeeded", run)
	}
	if len(read) != 0 || len(after) != 0 {
		t.Errorf("read %v and ran AfterSync %v, want nothing", read, after)
	}
	if l, err := e.tn.Library(ctx, silents.ID); err != nil || l.Title != "Silents" {
		t.Errorf("Silents = %+v, %v; want still listed", l, err)
	}
}

func TestALibrarySyncOfAForeignLibraryIsNotFound(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, _, err := e.svc.StartLibrarySync(ctx, e.tn, "no-such-library"); err == nil {
		t.Error("StartLibrarySync of an unknown library queued a sync")
	}
	// A job for a library that is gone fails at once.
	run, err := e.tn.EnqueueJob(ctx, SyncLibraryJobType, []byte("no-such-library"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if run, _ = e.tn.JobRun(ctx, run.ID); run.Status != store.JobFailed {
		t.Errorf("sync of a library that is gone = %+v, want failed", run)
	}
}

func TestALibrarySyncThatCannotReachPlexFails(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.sync(t)
	lib, _ := e.library(t)
	woke := 0
	e.svc.Wake = func() { woke++ }

	for _, tc := range []struct {
		name    string
		breakIt func()
	}{
		{"playlists fail", func() {
			newPMS := e.svc.NewPMS
			e.svc.NewPMS = func(baseURL, token string) (PMS, error) {
				pms, err := newPMS(baseURL, token)
				return failingPlaylists{pms}, err
			}
		}},
		{"plex is down", func() {
			down := httptest.NewServer(http.NotFoundHandler())
			down.Close()
			e.plexURL = down.URL
		}},
		{"no client", func() {
			e.svc.NewPMS = func(string, string) (PMS, error) { return nil, errors.New("bad address") }
		}},
		{"the token cannot be opened", func() {
			conn := e.conn
			conn.ServerTokenSealed = []byte("not sealed")
			if _, err := e.tn.SavePlexConnection(ctx, conn); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		tc.breakIt()
		if run := e.syncLibrary(t, lib.ID); run.Status != store.JobFailed || run.Error == "" ||
			(tc.name == "playlists fail" && !strings.Contains(run.Error, "playlists unavailable")) {
			t.Errorf("%s: library sync = %+v, want failed with a reason", tc.name, run)
		}
	}
	if woke != 4 {
		t.Errorf("woke the runner %d times, want once per sync queued", woke)
	}
}

// failingPlaylists is a PMS whose playlist list fails.
type failingPlaylists struct{ PMS }

func (failingPlaylists) Playlists(context.Context) ([]plex.Playlist, error) {
	return nil, errors.New("playlists unavailable")
}
