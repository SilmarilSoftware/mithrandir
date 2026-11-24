package plex

import (
	"context"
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
	contractPageSize  = 5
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

// TestContractPlexWrites checks the collection writes end to end through
// plex.tv discovery, the way apply will use them. It always runs against
// fakeplex, never real Plex, even when the contract token is set: writing to
// a real library needs a disposable test server first.
func TestContractPlexWrites(t *testing.T) {
	target := fakeTarget(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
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
	checkCollectionWrites(ctx, c, pms)
}

// checkCollectionWrites creates a collection from a section's first movies,
// changes its membership and deletes it, checking each step through the
// read calls. It leaves the section's collections as it found them.
func checkCollectionWrites(ctx context.Context, c checker, p *PMSClient) {
	c.t.Helper()
	sections, err := p.Sections(ctx)
	if err != nil {
		c.fatalf("Sections: %v", err)
	}
	i := slices.IndexFunc(sections, func(s Section) bool { return s.Type == "movie" })
	if i < 0 {
		c.fatalf("no movie section")
	}
	key := sections[i].Key
	page, err := p.Movies(ctx, key, 0, 3)
	if err != nil || len(page.Movies) < 3 {
		c.fatalf("Movies(%s) = %d movies, %v; need 3", key, len(page.Movies), err)
	}
	a, b, d := page.Movies[0].RatingKey, page.Movies[1].RatingKey, page.Movies[2].RatingKey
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

	col, err := p.CreateCollection(ctx, key, "Mithrandir contract check", []string{a, b})
	if err != nil {
		c.fatalf("CreateCollection: %v", err)
	}
	if !numeric(col.RatingKey) || col.Title != "Mithrandir contract check" {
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
