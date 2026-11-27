package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
)

const (
	ownerToken  = "owner-account-token"
	serverToken = "server-access-token"
)

var t0 = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

type fakeClock struct {
	now    time.Time
	sleeps int
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.sleeps++
	c.now = c.now.Add(d)
	return nil
}

func testManifest(t *testing.T) manifest {
	t.Helper()
	m, err := loadManifest("../../testdata/plex-seed/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fixture is a claimed, empty test server whose disk holds the manifest's
// media. With seeded, its sections already hold every title.
func fixture(m manifest, seeded bool) fakeplex.Fixture {
	fx := fakeplex.Fixture{
		User:   fakeplex.User{ID: 1, Username: "test-owner", AuthToken: ownerToken},
		Server: fakeplex.Server{Name: "mithrandir-test", MachineIdentifier: "seed-machine", Version: "1", AccessToken: serverToken, Owned: true},
		Media:  map[string][]fakeplex.Movie{},
	}
	key := 100
	for i, s := range m.Sections {
		sec := fakeplex.Section{Key: strconv.Itoa(i + 1), Title: s.Name, Type: s.Type, Location: s.Path}
		for _, it := range s.Items {
			fx.Media[s.Path] = append(fx.Media[s.Path], fakeplex.Movie{Title: it.Title})
			key++
			sec.Movies = append(sec.Movies, fakeplex.Movie{RatingKey: strconv.Itoa(key), Title: it.Title})
		}
		if seeded {
			fx.Sections = append(fx.Sections, sec)
		}
	}
	return fx
}

func newSeeder(t *testing.T, m manifest, f *fakeplex.Fake, c *fakeClock) (*seeder, *bytes.Buffer) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	id := plex.Identity{ClientIdentifier: "plexseed-test", Product: "plexseed"}
	tv, err := plex.NewTVClient(srv.URL, id, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	r := &redactor{}
	r.add(ownerToken)
	return &seeder{
		manifest: m, tv: tv, serverURL: srv.URL, token: ownerToken, id: id, hc: srv.Client(),
		clock: c, log: slog.New(slog.NewTextHandler(redactWriter{w: &logs, r: r}, nil)), redact: r,
		timeout: time.Minute, poll: 5 * time.Second,
	}, &logs
}

func routes(f *fakeplex.Fake) []string {
	var out []string
	for _, w := range f.Writes() {
		out = append(out, w.Method+" "+w.Path)
	}
	return out
}

func TestSeedCreatesSectionsAndWaitsForTheScan(t *testing.T) {
	m := testManifest(t)
	f := fakeplex.New(fixture(m, false), fakeplex.Options{ScanDelay: 2})
	c := &fakeClock{now: t0}
	s, logs := newSeeder(t, m, f, c)
	if err := s.run(context.Background()); err != nil {
		t.Fatalf("run: %v\n%s", err, logs)
	}
	writes := f.Writes()
	if len(writes) != 2 {
		t.Fatalf("writes = %v, want two section creates", routes(f))
	}
	for i, want := range []struct{ name, typ, agent, scanner, path string }{
		{"Films", "movie", "tv.plex.agents.movie", "Plex Movie", "/media/Films"},
		{"Shows", "show", "tv.plex.agents.series", "Plex TV Series", "/media/Shows"},
	} {
		q := writes[i].Query
		if writes[i].Route != "POST /library/sections" || q.Get("name") != want.name || q.Get("type") != want.typ ||
			q.Get("agent") != want.agent || q.Get("scanner") != want.scanner || q.Get("location") != want.path {
			t.Errorf("write %d = %s %v, want %+v", i, writes[i].Route, q, want)
		}
	}
	if c.sleeps != 2 {
		t.Errorf("slept %d times, want 2 (the scan delay)", c.sleeps)
	}
	for _, secret := range []string{ownerToken, serverToken} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("log holds a token:\n%s", logs)
		}
	}

	// Run again: the server matches now, so nothing is written or waited on.
	c2 := &fakeClock{now: t0}
	s2, logs2 := newSeeder(t, m, f, c2)
	if err := s2.run(context.Background()); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(f.Writes()) != 2 || c2.sleeps != 0 || !strings.Contains(logs2.String(), "sections match the manifest") {
		t.Errorf("second run wrote %v and slept %d times; log:\n%s", routes(f)[2:], c2.sleeps, logs2)
	}
}

func TestSeedScansASectionMissingATitle(t *testing.T) {
	m := testManifest(t)
	fx := fixture(m, true)
	fx.Sections[0].Movies = fx.Sections[0].Movies[1:]
	f := fakeplex.New(fx, fakeplex.Options{})
	c := &fakeClock{now: t0}
	s, logs := newSeeder(t, m, f, c)
	if err := s.run(context.Background()); err != nil {
		t.Fatalf("run: %v\n%s", err, logs)
	}
	if len(f.Writes()) != 0 || c.sleeps != 1 || !strings.Contains(logs.String(), `section=Films missing=1`) {
		t.Errorf("wrote %v, slept %d times; log:\n%s", routes(f), c.sleeps, logs)
	}
}

func TestSeedGivesUpWhenAScanNeverFinds(t *testing.T) {
	m := testManifest(t)
	fx := fixture(m, false)
	films := fx.Media["/media/Films"]
	fx.Media["/media/Films"] = films[:len(films)-1] // Metropolis is not on disk
	c := &fakeClock{now: t0}
	s, _ := newSeeder(t, m, fakeplex.New(fx, fakeplex.Options{}), c)
	err := s.run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Films lacks Metropolis") {
		t.Fatalf("run = %v, want it to name the missing title", err)
	}
	if waited := c.now.Sub(t0); waited < s.timeout || waited > s.timeout+s.poll {
		t.Errorf("waited %s, want about the %s timeout", waited, s.timeout)
	}
}

func TestSeedDeletesOnlyStaleTestOutputs(t *testing.T) {
	m := testManifest(t)
	fx := fixture(m, true)
	old, recent := t0.Add(-48*time.Hour).Unix(), t0.Add(-time.Hour).Unix()
	item := []string{fx.Sections[0].Movies[0].RatingKey}
	fx.Sections[0].Collections = []fakeplex.Collection{
		{RatingKey: "9001", Title: "mithrandir-test-run1-keaton", Items: item, AddedAt: old},
		{RatingKey: "9002", Title: "mithrandir-test-run2-keaton", Items: item, AddedAt: recent},
		{RatingKey: "9003", Title: "Buster Keaton", Items: item, AddedAt: old},
		{RatingKey: "9004", Title: "mithrandir-test-undated", Items: item},
	}
	fx.User.Playlists = []fakeplex.Collection{
		{RatingKey: "9101", Title: "mithrandir-test-run1-watch", Items: item, AddedAt: old},
		{RatingKey: "9102", Title: "Favourites", Items: item, AddedAt: old},
	}
	f := fakeplex.New(fx, fakeplex.Options{})
	s, logs := newSeeder(t, m, f, &fakeClock{now: t0})
	if err := s.run(context.Background()); err != nil {
		t.Fatalf("run: %v\n%s", err, logs)
	}
	got := strings.Join(routes(f), ", ")
	if got != "DELETE /library/sections/1/collection/9001, DELETE /playlists/9101" {
		t.Errorf("writes = %s, want only the two stale test outputs deleted", got)
	}
}

func TestSeedRefusesAServerThatDoesNotFit(t *testing.T) {
	for name, edit := range map[string]func(*manifest, *fakeplex.Fixture){
		"no such server": func(m *manifest, _ *fakeplex.Fixture) { m.Server = "someone-else" },
		"not owned":      func(_ *manifest, fx *fakeplex.Fixture) { fx.Server.Owned = false },
		"wrong type":     func(_ *manifest, fx *fakeplex.Fixture) { fx.Sections[0].Type = "show" },
	} {
		t.Run(name, func(t *testing.T) {
			m := testManifest(t)
			fx := fixture(m, true)
			edit(&m, &fx)
			f := fakeplex.New(fx, fakeplex.Options{})
			s, _ := newSeeder(t, m, f, &fakeClock{now: t0})
			if err := s.run(context.Background()); err == nil || len(f.Writes()) != 0 {
				t.Errorf("run = %v with writes %v, want an error and no writes", err, routes(f))
			}
		})
	}
}

func TestRedactWriter(t *testing.T) {
	var out bytes.Buffer
	r := &redactor{}
	r.add("account-secret")
	r.add("")
	log := slog.New(slog.NewTextHandler(redactWriter{w: &out, r: r}, nil))
	r.add("server-secret") // learned after the logger was made
	log.Info("token account-secret", "err", "server-secret leaked")
	if s := out.String(); strings.Contains(s, "secret") || strings.Count(s, "[redacted]") != 2 {
		t.Errorf("log = %q", s)
	}
}

func TestRunNeedsTokenAndServer(t *testing.T) {
	var stderr bytes.Buffer
	env := map[string]string{}
	if code := run(context.Background(), nil, func(k string) string { return env[k] }, &stderr); code != 2 {
		t.Errorf("run without a token = %d, want 2", code)
	}
	env["PLEX_TEST_OWNER_TOKEN"] = ownerToken
	env["PLEX_TEST_URL"] = "https://plex-test.example"
	stderr.Reset()
	code := run(context.Background(), []string{"-manifest", "no-such-file.json"}, func(k string) string { return env[k] }, &stderr)
	if code != 1 || strings.Contains(stderr.String(), ownerToken) {
		t.Errorf("run with a missing manifest = %d, log %q", code, stderr.String())
	}
}
