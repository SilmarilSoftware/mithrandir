package plex

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

// The Plex contract suite runs the same read-only checks against fakeplex
// on every test run and, when MITHRANDIR_CONTRACT_PLEX_TOKEN is set, against
// real plex.tv and the account's server instead. It checks shapes and
// invariants, never exact library contents, so it passes on any library.
// `make contract-plex` runs only this suite. See docs/factory.md.
const (
	envContractToken  = "MITHRANDIR_CONTRACT_PLEX_TOKEN"
	envContractServer = "MITHRANDIR_CONTRACT_PLEX_SERVER"
	envContractWrites = "MITHRANDIR_CONTRACT_PLEX_WRITES"
	// contractWritesDisposable is the only value of envContractWrites.
	contractWritesDisposable = "disposable"
	contractPageSize         = 5
)

// contractTarget is where the suite points the clients.
type contractTarget struct {
	name       string
	tvURL      string
	token      string
	serverName string // empty: the first owned server
	guard      *Guard
}

func fakeTarget(t *testing.T) contractTarget {
	t.Helper()
	fx, err := fakeplex.LoadFile(libraryFixture)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	srv := httptest.NewServer(fakeplex.New(fx, fakeplex.Options{}))
	t.Cleanup(srv.Close)
	return contractTarget{name: "fakeplex", tvURL: srv.URL, token: fx.User.AuthToken, guard: &Guard{AllowLoopback: true}}
}

func contractTargetFromEnv(t *testing.T) contractTarget {
	t.Helper()
	token := os.Getenv(envContractToken)
	if token == "" {
		return fakeTarget(t)
	}
	return contractTarget{name: "real Plex", tvURL: DefaultTVURL, token: token, serverName: os.Getenv(envContractServer), guard: &Guard{}}
}

// redactor removes secrets from everything the suite reports.
type redactor struct{ secrets []string }

func (r *redactor) add(s string) {
	if s != "" {
		r.secrets = append(r.secrets, s)
	}
}

func (r *redactor) clean(s string) string {
	for _, secret := range r.secrets {
		s = strings.ReplaceAll(s, secret, "[redacted]")
	}
	return s
}

// checker reports through t with secrets redacted.
type checker struct {
	t *testing.T
	r *redactor
}

func (c checker) errorf(format string, args ...any) {
	c.t.Helper()
	c.t.Error(c.r.clean(fmt.Sprintf(format, args...)))
}

func (c checker) fatalf(format string, args ...any) {
	c.t.Helper()
	c.t.Fatal(c.r.clean(fmt.Sprintf(format, args...)))
}

func TestContractRedactor(t *testing.T) {
	r := &redactor{}
	r.add("account-secret")
	r.add("")
	r.add("server-secret")
	got := r.clean("token account-secret and server-secret leaked")
	if got != "token [redacted] and [redacted] leaked" {
		t.Errorf("clean() = %q", got)
	}
}

func TestContractPlex(t *testing.T) {
	target := contractTargetFromEnv(t)
	t.Logf("Plex contract against %s", target.name)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	r := &redactor{}
	r.add(target.token)
	c := checker{t: t, r: r}

	tv, err := NewTVClient(target.tvURL, testIdentity, nil)
	if err != nil {
		c.fatalf("NewTVClient: %v", err)
	}
	server := checkTV(ctx, c, tv, target)
	r.add(server.AccessToken)
	pms := connect(ctx, c, server, target.guard)
	checkPMS(ctx, c, pms, server)
}

// checkTV checks the account and its resources and returns the server the
// rest of the suite reads.
func checkTV(ctx context.Context, c checker, tv *TVClient, target contractTarget) Server {
	c.t.Helper()
	if _, err := tv.User(ctx, "not-a-valid-token"); !errors.Is(err, ErrUnauthorized) {
		c.errorf("User(bad token) error = %v; want ErrUnauthorized", err)
	}

	u, err := tv.User(ctx, target.token)
	if err != nil {
		c.fatalf("User: %v", err)
	}
	if u.ID <= 0 || u.UUID == "" || (u.Username == "" && u.Title == "") {
		c.errorf("User has missing fields: id %d, uuid %q, username %q, title %q", u.ID, u.UUID, u.Username, u.Title)
	}

	servers, err := tv.Resources(ctx, target.token)
	if err != nil {
		c.fatalf("Resources: %v", err)
	}
	if len(servers) == 0 {
		c.fatalf("Resources returned no servers")
	}
	for _, s := range servers {
		if s.Name == "" || s.ClientIdentifier == "" || s.AccessToken == "" || len(s.Connections) == 0 {
			c.errorf("server %q: missing name, identifier, token or connections (connections: %d)", s.Name, len(s.Connections))
		}
		for _, conn := range s.Connections {
			u, err := url.Parse(conn.URI)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Scheme != conn.Protocol {
				c.errorf("server %q: connection URI %q does not match protocol %q", s.Name, conn.URI, conn.Protocol)
			}
		}
	}

	i := slices.IndexFunc(servers, func(s Server) bool {
		if target.serverName != "" {
			return s.Name == target.serverName
		}
		return s.Owned
	})
	if i < 0 {
		c.fatalf("no server named %q (or owned, when no name is set) among %d servers", target.serverName, len(servers))
	}
	return servers[i]
}

// connect tries the server's connections, direct local ones first, and
// returns a client for the first whose identity matches the resource.
func connect(ctx context.Context, c checker, s Server, g *Guard) *PMSClient {
	c.t.Helper()
	conns := slices.Clone(s.Connections)
	rank := func(conn Connection) int {
		switch {
		case conn.Relay:
			return 2
		case conn.Local:
			return 0
		}
		return 1
	}
	slices.SortStableFunc(conns, func(a, b Connection) int { return rank(a) - rank(b) })

	hc := NewGuardedHTTPClient(g)
	var failures []string
	for _, conn := range conns {
		p, err := NewPMSClient(conn.URI, s.AccessToken, testIdentity, hc)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", conn.URI, err))
			continue
		}
		id, err := p.Identity(ctx)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", conn.URI, err))
			continue
		}
		if id.MachineIdentifier != s.ClientIdentifier {
			c.fatalf("%s: identity %q does not match resource %q", conn.URI, id.MachineIdentifier, s.ClientIdentifier)
		}
		if id.Version == "" {
			c.errorf("%s: identity has no version", conn.URI)
		}
		return p
	}
	c.fatalf("no connection to server %q answered: %s", s.Name, strings.Join(failures, "; "))
	return nil
}

func numeric(key string) bool {
	return key != "" && strings.Trim(key, "0123456789") == ""
}

func checkMovie(c checker, where string, m Movie) {
	c.t.Helper()
	if !numeric(m.RatingKey) || m.GUID == "" || m.Title == "" {
		c.errorf("%s: movie has missing fields: ratingKey %q, guid %q, title %q", where, m.RatingKey, m.GUID, m.Title)
	}
	for _, id := range m.ExternalIDs {
		if scheme, rest, ok := strings.Cut(id, "://"); !ok || scheme == "" || rest == "" {
			c.errorf("%s: movie %s has malformed external ID %q", where, m.RatingKey, id)
		}
	}
}

func checkPMS(ctx context.Context, c checker, p *PMSClient, s Server) {
	c.t.Helper()
	bad, err := NewPMSClient(p.base.String(), "not-a-valid-token", testIdentity, p.hc)
	if err != nil {
		c.fatalf("NewPMSClient: %v", err)
	}
	if _, err := bad.Sections(ctx); !errors.Is(err, ErrUnauthorized) {
		c.errorf("Sections(bad token) error = %v; want ErrUnauthorized", err)
	}

	sections, err := p.Sections(ctx)
	if err != nil {
		c.fatalf("Sections: %v", err)
	}
	seen := map[string]bool{}
	movieKey := ""
	for _, sec := range sections {
		if !numeric(sec.Key) || sec.Title == "" || sec.Type == "" || seen[sec.Key] {
			c.errorf("section %+v: key must be numeric and unique, title and type set", sec)
		}
		seen[sec.Key] = true
		if sec.Type == "movie" && movieKey == "" {
			movieKey = sec.Key
		}
	}
	if movieKey == "" {
		c.fatalf("server %q has no movie section among %d sections", s.Name, len(sections))
	}

	checkMoviePaging(ctx, c, p, movieKey)
	checkCollections(ctx, c, p, movieKey)
	if showKey := showSectionKey(ctx, c, p); showKey != "" {
		checkShows(ctx, c, p, showKey)
		checkCollections(ctx, c, p, showKey)
	}

	if _, err := p.Item(ctx, "999999999"); !errors.Is(err, ErrNotFound) {
		c.errorf("Item(missing) error = %v; want ErrNotFound", err)
	}
}

func checkMoviePaging(ctx context.Context, c checker, p *PMSClient, key string) {
	c.t.Helper()
	first, err := p.Movies(ctx, key, 0, contractPageSize)
	if err != nil {
		c.fatalf("Movies(page 1): %v", err)
	}
	if first.Offset != 0 || first.Total < len(first.Movies) || len(first.Movies) > contractPageSize {
		c.fatalf("Movies(page 1): offset %d, total %d, %d movies", first.Offset, first.Total, len(first.Movies))
	}
	if first.Total == 0 {
		c.fatalf("movie section %s is empty; the contract needs at least one movie", key)
	}
	if want := min(first.Total, contractPageSize); len(first.Movies) != want {
		c.errorf("Movies(page 1) = %d movies; want %d", len(first.Movies), want)
	}
	withIDs := 0
	keys := map[string]bool{}
	for _, m := range first.Movies {
		checkMovie(c, "page 1", m)
		keys[m.RatingKey] = true
		if len(m.ExternalIDs) > 0 {
			withIDs++
		}
	}
	if withIDs == 0 {
		c.errorf("Movies(page 1): no movie has external IDs; includeGuids may have stopped working")
	}

	if first.Total > contractPageSize {
		second, err := p.Movies(ctx, key, contractPageSize, contractPageSize)
		if err != nil {
			c.fatalf("Movies(page 2): %v", err)
		}
		if second.Offset != contractPageSize || second.Total != first.Total || len(second.Movies) == 0 {
			c.errorf("Movies(page 2): offset %d, total %d (page 1 said %d), %d movies", second.Offset, second.Total, first.Total, len(second.Movies))
		}
		for _, m := range second.Movies {
			checkMovie(c, "page 2", m)
			if keys[m.RatingKey] {
				c.errorf("Movies(page 2) repeats movie %s from page 1", m.RatingKey)
			}
		}
	}

	last, err := p.Movies(ctx, key, first.Total-1, contractPageSize)
	if err != nil {
		c.fatalf("Movies(last page): %v", err)
	}
	if last.Offset != first.Total-1 || last.Total != first.Total || len(last.Movies) != 1 {
		c.errorf("Movies(last page): offset %d, total %d, %d movies; want offset %d and one movie", last.Offset, last.Total, len(last.Movies), first.Total-1)
	}

	m := first.Movies[0]
	item, err := p.Item(ctx, m.RatingKey)
	if err != nil {
		c.fatalf("Item(%s): %v", m.RatingKey, err)
	}
	if item.RatingKey != m.RatingKey || item.GUID != m.GUID || item.Title != m.Title || item.Year != m.Year {
		c.errorf("Item(%s) = %q %q (%d); the section page said %q %q (%d)", m.RatingKey, item.GUID, item.Title, item.Year, m.GUID, m.Title, m.Year)
	}
}

// checkShows checks the first page of a show section: each show carries
// its counts, and reads back the same through Item.
func checkShows(ctx context.Context, c checker, p *PMSClient, key string) {
	c.t.Helper()
	page, err := p.Shows(ctx, key, 0, contractPageSize)
	if err != nil {
		c.fatalf("Shows(page 1): %v", err)
	}
	if page.Offset != 0 || page.Total < len(page.Movies) || len(page.Movies) != min(page.Total, contractPageSize) {
		c.fatalf("Shows(page 1): offset %d, total %d, %d shows", page.Offset, page.Total, len(page.Movies))
	}
	for _, sh := range page.Movies {
		checkMovie(c, "show page 1", sh)
		if sh.Seasons <= 0 || sh.Episodes < sh.Seasons || len(sh.Directors) > 0 {
			c.errorf("show %s: %d seasons, %d episodes, directors %v; want counts and no directors", sh.RatingKey, sh.Seasons, sh.Episodes, sh.Directors)
		}
	}
	sh := page.Movies[0]
	item, err := p.Item(ctx, sh.RatingKey)
	if err != nil {
		c.fatalf("Item(show %s): %v", sh.RatingKey, err)
	}
	if item.Title != sh.Title || item.Seasons != sh.Seasons || item.Episodes != sh.Episodes {
		c.errorf("Item(show %s) = %q, %d seasons, %d episodes; the page said %q, %d, %d", sh.RatingKey, item.Title, item.Seasons, item.Episodes, sh.Title, sh.Seasons, sh.Episodes)
	}
}

// showSectionKey returns the key of the server's first show section that
// holds a show, or "" when there is none, which the suite logs and skips.
func showSectionKey(ctx context.Context, c checker, p *PMSClient) string {
	c.t.Helper()
	sections, err := p.Sections(ctx)
	if err != nil {
		c.fatalf("Sections: %v", err)
	}
	for _, sec := range sections {
		if sec.Type != "show" {
			continue
		}
		page, err := p.Shows(ctx, sec.Key, 0, 1)
		if err != nil {
			c.fatalf("Shows(%s): %v", sec.Key, err)
		}
		if page.Total > 0 {
			return sec.Key
		}
	}
	c.t.Log("no show section with a show; shows not checked")
	return ""
}

func checkCollections(ctx context.Context, c checker, p *PMSClient, key string) {
	c.t.Helper()
	cols, err := p.Collections(ctx, key)
	if err != nil {
		c.fatalf("Collections: %v", err)
	}
	for _, col := range cols {
		if !numeric(col.RatingKey) || col.Title == "" || col.ChildCount < 0 {
			c.errorf("collection %+v: rating key must be numeric, title set, child count not negative", col)
		}
	}
	i := slices.IndexFunc(cols, func(col Collection) bool { return col.ChildCount > 0 })
	if i < 0 {
		c.t.Logf("no non-empty collection in section %s; collection items not checked", key)
		return
	}
	items, err := p.CollectionItems(ctx, cols[i].RatingKey)
	if err != nil {
		c.fatalf("CollectionItems(%s): %v", cols[i].RatingKey, err)
	}
	if len(items) != cols[i].ChildCount {
		c.errorf("CollectionItems(%s) = %d movies; the collection says %d", cols[i].RatingKey, len(items), cols[i].ChildCount)
	}
	for _, m := range items {
		checkMovie(c, "collection "+cols[i].RatingKey, m)
	}
}

// TestContractPlexWrites checks the collection and playlist writes end to
// end through plex.tv discovery, the way apply uses them. It runs against
// fakeplex, even when the contract token is set, unless
// MITHRANDIR_CONTRACT_PLEX_WRITES=disposable is set too: that switch is only
// for the disposable test server (docs/testing.md, "Real Plex"), never a
// real library. Everything it creates is named mithrandir-test-<run id>-...
// and deleted when the test ends, also when a check fails.
func TestContractPlexWrites(t *testing.T) {
	onReal, err := contractWriteMode(os.Getenv(envContractWrites), os.Getenv(envContractToken))
	if err != nil {
		t.Fatal(err)
	}
	target := fakeTarget(t)
	if onReal {
		target = contractTargetFromEnv(t)
	}
	t.Logf("Plex contract writes against %s", target.name)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	r := &redactor{}
	r.add(target.token)
	c := checker{t: t, r: r}

	tv, err := NewTVClient(target.tvURL, testIdentity, nil)
	if err != nil {
		c.fatalf("NewTVClient: %v", err)
	}
	server := checkTV(ctx, c, tv, target)
	r.add(server.AccessToken)
	pms := connect(ctx, c, server, target.guard)
	key := movieSectionKey(ctx, c, pms)
	showKey := showSectionKey(ctx, c, pms)

	prefix := contractRunPrefix(contractRunID(t))
	t.Cleanup(func() {
		// The test's context may have run out; cleanup gets its own.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := cleanupContractWrites(ctx, pms, []string{key, showKey}, prefix); err != nil {
			c.errorf("cleanup of %s*: %v", prefix, err)
		}
	})
	checkCollectionWrites(ctx, c, pms, key, prefix+"collection")
	checkPlaylistWrites(ctx, c, pms, key, prefix+"playlist")
	if showKey != "" {
		checkShowCollectionWrites(ctx, c, pms, showKey, prefix+"shows")
		checkShowPlaylistWrites(ctx, c, pms, showKey, prefix+"show playlist")
	}
}

// checkShowPlaylistWrites creates a playlist named title from a show
// section's first show and deletes it, checking that Plex puts every
// episode of the show in it, each entry naming the show, and that removing
// one entry leaves the others.
func checkShowPlaylistWrites(ctx context.Context, c checker, p *PMSClient, key, title string) {
	c.t.Helper()
	page, err := p.Shows(ctx, key, 0, 1)
	if err != nil || len(page.Movies) == 0 {
		c.fatalf("Shows(%s) = %d shows, %v; need one", key, len(page.Movies), err)
	}
	show := page.Movies[0]
	if show.Episodes <= 0 {
		c.fatalf("show %s has %d episodes; the contract needs one with episodes", show.RatingKey, show.Episodes)
	}
	entries := func(pl string) []string {
		c.t.Helper()
		items, err := p.PlaylistItems(ctx, pl)
		if err != nil {
			c.fatalf("PlaylistItems(%s): %v", pl, err)
		}
		ids := make([]string, 0, len(items))
		for _, it := range items {
			if it.Item.RatingKey != show.RatingKey || it.Item.Title != show.Title {
				c.errorf("playlist %s entry %s plays %q (%s); want an episode of %q (%s)",
					pl, it.PlaylistItemID, it.Item.Title, it.Item.RatingKey, show.Title, show.RatingKey)
			}
			if slices.Contains(ids, it.PlaylistItemID) {
				c.errorf("playlist %s repeats entry %s", pl, it.PlaylistItemID)
			}
			ids = append(ids, it.PlaylistItemID)
		}
		return ids
	}

	pl, err := p.CreatePlaylist(ctx, title, []string{show.RatingKey})
	if err != nil {
		c.fatalf("CreatePlaylist(show): %v", err)
	}
	ids := entries(pl.RatingKey)
	if len(ids) != show.Episodes {
		c.errorf("playlist of show %s holds %d entries; want its %d episodes", show.RatingKey, len(ids), show.Episodes)
	}
	if err := p.RemoveFromPlaylist(ctx, pl.RatingKey, ids[0]); err != nil {
		c.fatalf("RemoveFromPlaylist(episode): %v", err)
	}
	if left := entries(pl.RatingKey); len(left) != len(ids)-1 {
		c.errorf("after removing one episode the playlist holds %d entries; want %d", len(left), len(ids)-1)
	}
	if err := p.DeletePlaylist(ctx, pl.RatingKey); err != nil {
		c.fatalf("DeletePlaylist(show): %v", err)
	}
	if _, err := p.Item(ctx, show.RatingKey); err != nil {
		c.errorf("Item(%s) after the playlist was deleted: %v", show.RatingKey, err)
	}
}

// checkShowCollectionWrites creates a collection named title from a show
// section's first show and deletes it, checking that Plex keeps it as a
// collection of shows.
func checkShowCollectionWrites(ctx context.Context, c checker, p *PMSClient, key, title string) {
	c.t.Helper()
	page, err := p.Shows(ctx, key, 0, 1)
	if err != nil || len(page.Movies) == 0 {
		c.fatalf("Shows(%s) = %d shows, %v; need one", key, len(page.Movies), err)
	}
	show := page.Movies[0].RatingKey
	col, err := p.CreateCollection(ctx, key, "show", title, []string{show})
	if err != nil {
		c.fatalf("CreateCollection(shows): %v", err)
	}
	cols, err := p.Collections(ctx, key)
	if err != nil {
		c.fatalf("Collections(shows): %v", err)
	}
	i := slices.IndexFunc(cols, func(x Collection) bool { return x.RatingKey == col.RatingKey })
	if i < 0 || cols[i].Title != title || cols[i].Subtype != "show" || cols[i].ChildCount != 1 {
		c.errorf("Collections(shows) = %+v; want %s, a collection of one show", cols, col.RatingKey)
	}
	items, err := p.CollectionItems(ctx, col.RatingKey)
	if err != nil || len(items) != 1 || items[0].RatingKey != show || items[0].Seasons <= 0 {
		c.errorf("CollectionItems(shows) = %+v, %v; want show %s with its counts", items, err, show)
	}
	if err := p.DeleteCollection(ctx, show); !errors.Is(err, ErrNotCollection) {
		c.errorf("DeleteCollection(show %s) error = %v; want ErrNotCollection", show, err)
	}
	if err := p.DeleteCollection(ctx, col.RatingKey); err != nil {
		c.fatalf("DeleteCollection(shows): %v", err)
	}
	if _, err := p.Item(ctx, show); err != nil {
		c.errorf("Item(%s) after the collection was deleted: %v", show, err)
	}
}

// contractWriteMode reports whether the write suites run against real Plex.
// Only the exact value "disposable" turns them on, and then a token is
// required, so a typo or a missing secret fails instead of quietly testing
// fakeplex.
func contractWriteMode(writes, token string) (bool, error) {
	switch writes {
	case "":
		return false, nil
	case contractWritesDisposable:
		if token == "" {
			return false, fmt.Errorf("%s=%s needs %s set", envContractWrites, contractWritesDisposable, envContractToken)
		}
		return true, nil
	}
	return false, fmt.Errorf("%s=%q: the only value is %q, and only for the disposable test server", envContractWrites, writes, contractWritesDisposable)
}

// contractRunID names this run: the GitHub Actions run and attempt when
// there is one, otherwise random.
func contractRunID(t *testing.T) string {
	t.Helper()
	if id := os.Getenv("GITHUB_RUN_ID"); id != "" {
		if attempt := os.Getenv("GITHUB_RUN_ATTEMPT"); attempt != "" {
			return id + "-" + attempt
		}
		return id
	}
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return hex.EncodeToString(b)
}

// contractRunPrefix starts the name of everything a run creates.
func contractRunPrefix(runID string) string { return "mithrandir-test-" + runID + "-" }

// cleanupContractWrites deletes the sections' collections and the
// account's playlists whose titles start with prefix, then checks none is
// left. A section key of "" is skipped. Anything already gone is fine.
func cleanupContractWrites(ctx context.Context, p *PMSClient, sectionKeys []string, prefix string) error {
	sectionKeys = slices.DeleteFunc(slices.Clone(sectionKeys), func(k string) bool { return k == "" })
	var errs []error
	for _, key := range sectionKeys {
		cols, err := p.Collections(ctx, key)
		if err != nil {
			return fmt.Errorf("Collections(%s): %w", key, err)
		}
		for _, col := range cols {
			if strings.HasPrefix(col.Title, prefix) {
				if err := p.DeleteCollection(ctx, col.RatingKey); err != nil && !errors.Is(err, ErrNotFound) {
					errs = append(errs, fmt.Errorf("DeleteCollection(%s): %w", col.RatingKey, err))
				}
			}
		}
	}
	pls, err := p.Playlists(ctx)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("Playlists: %w", err))...)
	}
	for _, pl := range pls {
		if strings.HasPrefix(pl.Title, prefix) {
			if err := p.DeletePlaylist(ctx, pl.RatingKey); err != nil && !errors.Is(err, ErrNotFound) {
				errs = append(errs, fmt.Errorf("DeletePlaylist(%s): %w", pl.RatingKey, err))
			}
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	left := 0
	for _, key := range sectionKeys {
		cols, err := p.Collections(ctx, key)
		if err != nil {
			return fmt.Errorf("Collections(%s) after deleting: %w", key, err)
		}
		left += countPrefixed(cols, func(c Collection) string { return c.Title }, prefix)
	}
	if pls, err = p.Playlists(ctx); err != nil {
		return fmt.Errorf("Playlists after deleting: %w", err)
	}
	left += countPrefixed(pls, func(p Playlist) string { return p.Title }, prefix)
	if left > 0 {
		return fmt.Errorf("%d left after deleting", left)
	}
	return nil
}

func countPrefixed[T any](xs []T, title func(T) string, prefix string) int {
	n := 0
	for _, x := range xs {
		if strings.HasPrefix(title(x), prefix) {
			n++
		}
	}
	return n
}

// movieSectionKey returns the key of the server's first movie section.
func movieSectionKey(ctx context.Context, c checker, p *PMSClient) string {
	c.t.Helper()
	sections, err := p.Sections(ctx)
	if err != nil {
		c.fatalf("Sections: %v", err)
	}
	i := slices.IndexFunc(sections, func(s Section) bool { return s.Type == "movie" })
	if i < 0 {
		c.fatalf("no movie section")
	}
	return sections[i].Key
}

// firstMovies returns the rating keys of a section's first three movies.
func firstMovies(ctx context.Context, c checker, p *PMSClient, key string) (string, string, string) {
	c.t.Helper()
	page, err := p.Movies(ctx, key, 0, 3)
	if err != nil || len(page.Movies) < 3 {
		c.fatalf("Movies(%s) = %d movies, %v; need 3", key, len(page.Movies), err)
	}
	return page.Movies[0].RatingKey, page.Movies[1].RatingKey, page.Movies[2].RatingKey
}

// checkCollectionWrites creates a collection named title from a section's
// first movies, changes its membership and deletes it, checking each step
// through the read calls. It leaves the section's collections as it found
// them.
func checkCollectionWrites(ctx context.Context, c checker, p *PMSClient, key, title string) {
	c.t.Helper()
	a, b, d := firstMovies(ctx, c, p, key)
	before, err := p.Collections(ctx, key)
	if err != nil {
		c.fatalf("Collections: %v", err)
	}

	members := func(col string, want ...string) {
		c.t.Helper()
		items, err := p.CollectionItems(ctx, col)
		if err != nil {
			c.fatalf("CollectionItems(%s): %v", col, err)
		}
		got := make([]string, 0, len(items))
		for _, m := range items {
			got = append(got, m.RatingKey)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			c.errorf("collection %s holds %v; want %v", col, got, want)
		}
	}

	col, err := p.CreateCollection(ctx, key, "movie", title, []string{a, b})
	if err != nil {
		c.fatalf("CreateCollection: %v", err)
	}
	if !numeric(col.RatingKey) || col.Title != title {
		c.errorf("CreateCollection() = %+v", col)
	}
	members(col.RatingKey, a, b)
	if err := p.AddToCollection(ctx, col.RatingKey, []string{d}); err != nil {
		c.fatalf("AddToCollection: %v", err)
	}
	members(col.RatingKey, a, b, d)
	if err := p.RemoveFromCollection(ctx, col.RatingKey, a); err != nil {
		c.fatalf("RemoveFromCollection: %v", err)
	}
	members(col.RatingKey, b, d)
	if err := p.DeleteCollection(ctx, a); !errors.Is(err, ErrNotCollection) {
		c.errorf("DeleteCollection(movie %s) error = %v; want ErrNotCollection", a, err)
	}
	if err := p.DeleteCollection(ctx, col.RatingKey); err != nil {
		c.fatalf("DeleteCollection: %v", err)
	}
	after, err := p.Collections(ctx, key)
	if err != nil || !slices.Equal(after, before) {
		c.errorf("Collections after delete = %+v, %v; want %+v", after, err, before)
	}
	if _, err := p.Item(ctx, a); err != nil {
		c.errorf("Item(%s) after the collection was deleted: %v", a, err)
	}
}

// checkPlaylistWrites creates a playlist named title from a section's first
// movies, adds and removes an entry and deletes it, checking each step
// through the read calls. It leaves the account's playlists as it found
// them.
func checkPlaylistWrites(ctx context.Context, c checker, p *PMSClient, key, title string) {
	c.t.Helper()
	a, b, d := firstMovies(ctx, c, p, key)
	before, err := p.Playlists(ctx)
	if err != nil {
		c.fatalf("Playlists: %v", err)
	}

	entries := func(pl string, want ...string) []string {
		c.t.Helper()
		items, err := p.PlaylistItems(ctx, pl)
		if err != nil {
			c.fatalf("PlaylistItems(%s): %v", pl, err)
		}
		var got, ids []string
		for _, it := range items {
			got = append(got, it.Item.RatingKey)
			ids = append(ids, it.PlaylistItemID)
		}
		if !slices.Equal(got, want) {
			c.fatalf("playlist %s holds %v; want %v in that order", pl, got, want)
		}
		return ids
	}

	pl, err := p.CreatePlaylist(ctx, title, []string{a, b})
	if err != nil {
		c.fatalf("CreatePlaylist: %v", err)
	}
	if !numeric(pl.RatingKey) || pl.Title != title || pl.Smart {
		c.errorf("CreatePlaylist() = %+v", pl)
	}
	entries(pl.RatingKey, a, b)
	if err := p.AddToPlaylist(ctx, pl.RatingKey, []string{d}); err != nil {
		c.fatalf("AddToPlaylist: %v", err)
	}
	ids := entries(pl.RatingKey, a, b, d)
	if err := p.RemoveFromPlaylist(ctx, pl.RatingKey, ids[0]); err != nil {
		c.fatalf("RemoveFromPlaylist: %v", err)
	}
	entries(pl.RatingKey, b, d)
	if err := p.DeletePlaylist(ctx, pl.RatingKey); err != nil {
		c.fatalf("DeletePlaylist: %v", err)
	}
	if _, err := p.PlaylistItems(ctx, pl.RatingKey); !errors.Is(err, ErrNotFound) {
		c.errorf("PlaylistItems(deleted) error = %v; want ErrNotFound", err)
	}
	after, err := p.Playlists(ctx)
	if err != nil || !slices.Equal(after, before) {
		c.errorf("Playlists after delete = %+v, %v; want %+v", after, err, before)
	}
	if _, err := p.Item(ctx, a); err != nil {
		c.errorf("Item(%s) after the playlist was deleted: %v", a, err)
	}
}

func TestContractWriteMode(t *testing.T) {
	tests := []struct {
		name, writes, token string
		onReal              bool
		wantErr             bool
	}{
		{name: "no switch", onReal: false},
		{name: "token without the switch stays on fakeplex", token: "tok", onReal: false},
		{name: "switch and token", writes: "disposable", token: "tok", onReal: true},
		{name: "switch without token", writes: "disposable", wantErr: true},
		{name: "any other value", writes: "1", token: "tok", wantErr: true},
		{name: "case matters", writes: "Disposable", token: "tok", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			onReal, err := contractWriteMode(tt.writes, tt.token)
			if onReal != tt.onReal || (err != nil) != tt.wantErr {
				t.Errorf("contractWriteMode(%q, %q) = %v, %v; want %v, error %v", tt.writes, tt.token, onReal, err, tt.onReal, tt.wantErr)
			}
		})
	}
}

// Cleanup removes only this run's collections and playlists.
func TestContractCleanup(t *testing.T) {
	ctx := context.Background()
	p, _, _, _ := newPMS(t, "fake-server-token")
	mine, other := contractRunPrefix("run1"), contractRunPrefix("run2")
	var keep []string
	for _, title := range []string{mine + "collection", other + "collection", "Keep me"} {
		col, err := p.CreateCollection(ctx, "1", "movie", title, []string{"2001"})
		if err != nil {
			t.Fatalf("CreateCollection(%s): %v", title, err)
		}
		if title != mine+"collection" {
			keep = append(keep, col.RatingKey)
		}
	}
	for _, title := range []string{mine + "shows", other + "shows"} {
		col, err := p.CreateCollection(ctx, "2", "show", title, []string{"3000"})
		if err != nil {
			t.Fatalf("CreateCollection(%s): %v", title, err)
		}
		if title != mine+"shows" {
			keep = append(keep, col.RatingKey)
		}
	}
	for _, title := range []string{mine + "playlist", mine + "playlist", other + "playlist", "Keep me"} {
		pl, err := p.CreatePlaylist(ctx, title, []string{"2001"})
		if err != nil {
			t.Fatalf("CreatePlaylist(%s): %v", title, err)
		}
		if title != mine+"playlist" {
			keep = append(keep, pl.RatingKey)
		}
	}

	if err := cleanupContractWrites(ctx, p, []string{"1", "2", ""}, mine); err != nil {
		t.Fatalf("cleanupContractWrites: %v", err)
	}
	var left []string
	movieCols, _ := p.Collections(ctx, "1")
	showCols, _ := p.Collections(ctx, "2")
	for _, col := range append(movieCols, showCols...) {
		if strings.HasPrefix(col.Title, "mithrandir-test-") || col.Title == "Keep me" {
			left = append(left, col.RatingKey)
		}
	}
	pls, _ := p.Playlists(ctx)
	for _, pl := range pls {
		if strings.HasPrefix(pl.Title, "mithrandir-test-") || pl.Title == "Keep me" {
			left = append(left, pl.RatingKey)
		}
	}
	slices.Sort(left)
	slices.Sort(keep)
	if !slices.Equal(left, keep) {
		t.Errorf("left after cleanup = %v; want %v", left, keep)
	}
	if err := cleanupContractWrites(ctx, p, []string{"1", "2"}, mine); err != nil {
		t.Errorf("second cleanup: %v", err)
	}
}

func TestContractRunPrefix(t *testing.T) {
	t.Setenv("GITHUB_RUN_ID", "")
	a, b := contractRunID(t), contractRunID(t)
	if a == b || len(a) != 8 {
		t.Errorf("random run IDs %q, %q; want two different 8-character IDs", a, b)
	}
	t.Setenv("GITHUB_RUN_ID", "123")
	t.Setenv("GITHUB_RUN_ATTEMPT", "2")
	if got := contractRunPrefix(contractRunID(t)); got != "mithrandir-test-123-2-" {
		t.Errorf("prefix = %q", got)
	}
}
