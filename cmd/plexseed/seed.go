package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/plex"
)

// testPrefix names everything a real-Plex write test creates.
const testPrefix = "mithrandir-test-"

// staleAfter is how old a test collection or playlist must be before the
// seeder deletes it, so it never removes one a running test still uses.
const staleAfter = 24 * time.Hour

// sectionKinds are the agent and scanner Plex needs for each section type,
// as python-plexapi sends them.
var sectionKinds = map[string]struct{ agent, scanner string }{
	"movie": {"tv.plex.agents.movie", "Plex Movie"},
	"show":  {"tv.plex.agents.series", "Plex TV Series"},
}

// manifest is testdata/plex-seed/manifest.json. Only what the seeder needs
// is read; the media script reads the rest.
type manifest struct {
	Server   string `json:"server"`
	Sections []struct {
		Name  string `json:"name"`
		Type  string `json:"type"`
		Path  string `json:"path"`
		Items []struct {
			Title string `json:"title"`
		} `json:"items"`
	} `json:"sections"`
}

func loadManifest(path string) (manifest, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the manifest path is the operator's own flag
	if err != nil {
		return manifest{}, fmt.Errorf("read manifest: %w", err)
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return manifest{}, fmt.Errorf("%s: %w", path, err)
	}
	var errs []error
	if m.Server == "" || len(m.Sections) == 0 {
		errs = append(errs, errors.New("needs a server and at least one section"))
	}
	for i, s := range m.Sections {
		_, known := sectionKinds[s.Type]
		if s.Name == "" || !known || !strings.HasPrefix(s.Path, "/") || len(s.Items) == 0 {
			errs = append(errs, fmt.Errorf("sections[%d] needs a name, a type of movie or show, an absolute path and items", i))
		}
		for j, it := range s.Items {
			if it.Title == "" {
				errs = append(errs, fmt.Errorf("sections[%d].items[%d] has no title", i, j))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return manifest{}, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// clock is injected so tests never wait on wall-clock time.
type clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// redactor replaces every secret it has been given in what is logged.
type redactor struct {
	mu      sync.Mutex
	secrets []string
}

func (r *redactor) add(s string) {
	if s == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.secrets = append(r.secrets, s)
}

func (r *redactor) clean(s string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, secret := range r.secrets {
		s = strings.ReplaceAll(s, secret, "[redacted]")
	}
	return s
}

// redactWriter cleans each log record, which slog writes in one call.
type redactWriter struct {
	w io.Writer
	r *redactor
}

func (rw redactWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(rw.w, rw.r.clean(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// seeder makes the test server match the manifest.
type seeder struct {
	manifest  manifest
	tv        plex.TV
	serverURL string
	token     string // the owner's plex.tv token
	id        plex.Identity
	hc        *http.Client
	clock     clock
	log       *slog.Logger
	redact    *redactor
	// timeout bounds the wait for scans; poll is the time between checks.
	timeout, poll time.Duration
}

// server is the test server, reached with its own access token.
type server struct {
	pms   *plex.PMSClient
	base  *url.URL
	token string
}

func (s *seeder) run(ctx context.Context) error {
	srv, err := s.connect(ctx)
	if err != nil {
		return err
	}
	if err := s.matchSections(ctx, srv); err != nil {
		return err
	}
	return s.cleanUp(ctx, srv)
}

// connect finds the manifest's server among those the owner owns on
// plex.tv and checks that serverURL answers as that server.
func (s *seeder) connect(ctx context.Context) (server, error) {
	servers, err := s.tv.Resources(ctx, s.token)
	if err != nil {
		return server{}, fmt.Errorf("plex.tv resources: %w", err)
	}
	i := slices.IndexFunc(servers, func(sv plex.Server) bool { return sv.Owned && sv.Name == s.manifest.Server })
	if i < 0 {
		return server{}, fmt.Errorf("plex.tv lists no server named %q owned by this token", s.manifest.Server)
	}
	sv := servers[i]
	s.redact.add(sv.AccessToken)
	advertised := slices.ContainsFunc(sv.Connections, func(c plex.Connection) bool { return sameEndpoint(c.URI, s.serverURL) })
	s.log.Info("server found on plex.tv", "name", sv.Name, "url_advertised", advertised)

	pms, err := plex.NewPMSClient(s.serverURL, sv.AccessToken, s.id, s.hc)
	if err != nil {
		return server{}, err
	}
	ident, err := pms.Identity(ctx)
	if err != nil {
		return server{}, err
	}
	if ident.MachineIdentifier != sv.ClientIdentifier {
		return server{}, fmt.Errorf("%s answers as a different server than plex.tv's %q", s.serverURL, sv.Name)
	}
	base, _ := url.Parse(s.serverURL) // NewPMSClient parsed it
	return server{pms: pms, base: base, token: sv.AccessToken}, nil
}

// sameEndpoint compares two URLs by scheme, host and port.
func sameEndpoint(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	if errA != nil || errB != nil {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return ua.Scheme == ub.Scheme && strings.EqualFold(ua.Hostname(), ub.Hostname()) && port(ua) == port(ub)
}

// matchSections creates missing sections, scans any section that lacks a
// manifest title, and waits until every section holds its titles.
func (s *seeder) matchSections(ctx context.Context, srv server) error {
	keys, err := s.sectionKeys(ctx, srv, true)
	if err != nil {
		return err
	}
	if len(keys) < len(s.manifest.Sections) {
		if keys, err = s.sectionKeys(ctx, srv, false); err != nil {
			return err
		}
	}
	var scanning []string
	for _, want := range s.manifest.Sections {
		missing, err := s.missing(ctx, srv, keys[want.Name], want.Name)
		if err != nil {
			return err
		}
		if len(missing) == 0 {
			continue
		}
		if err := srv.do(ctx, s, "scan section", http.MethodGet, "/library/sections/"+keys[want.Name]+"/refresh", nil, nil); err != nil {
			return err
		}
		s.log.Info("scanning section", "section", want.Name, "missing", len(missing))
		scanning = append(scanning, want.Name)
	}
	if len(scanning) == 0 {
		s.log.Info("sections match the manifest")
		return nil
	}
	deadline := s.clock.Now().Add(s.timeout)
	for {
		if err := s.clock.Sleep(ctx, s.poll); err != nil {
			return err
		}
		var still []string
		for _, name := range scanning {
			missing, err := s.missing(ctx, srv, keys[name], name)
			if err != nil {
				return err
			}
			if len(missing) > 0 {
				still = append(still, fmt.Sprintf("%s lacks %s", name, strings.Join(missing, ", ")))
			}
		}
		if len(still) == 0 {
			s.log.Info("sections hold the manifest's titles")
			return nil
		}
		if !s.clock.Now().Before(deadline) {
			return fmt.Errorf("scan not done after %s: %s", s.timeout, strings.Join(still, "; "))
		}
	}
}

// sectionKeys maps each manifest section to its key on the server. With
// create set, it first creates the sections the server lacks.
func (s *seeder) sectionKeys(ctx context.Context, srv server, create bool) (map[string]string, error) {
	have, err := srv.pms.Sections(ctx)
	if err != nil {
		return nil, err
	}
	keys := map[string]string{}
	for _, want := range s.manifest.Sections {
		i := slices.IndexFunc(have, func(h plex.Section) bool { return h.Title == want.Name })
		switch {
		case i >= 0 && have[i].Type != want.Type:
			return nil, fmt.Errorf("section %q is a %s section, want %s", want.Name, have[i].Type, want.Type)
		case i >= 0 && strings.Trim(have[i].Key, "0123456789") == "" && have[i].Key != "":
			keys[want.Name] = have[i].Key
		case i >= 0:
			return nil, fmt.Errorf("section %q has key %q, not a number", want.Name, have[i].Key)
		case create:
			kind := sectionKinds[want.Type]
			q := url.Values{"name": {want.Name}, "type": {want.Type}, "agent": {kind.agent},
				"scanner": {kind.scanner}, "language": {"en-US"}, "location": {want.Path}}
			if err := srv.do(ctx, s, "create section", http.MethodPost, "/library/sections", q, nil); err != nil {
				return nil, err
			}
			s.log.Info("created section", "section", want.Name, "type", want.Type, "path", want.Path)
		default:
			return nil, fmt.Errorf("section %q is still missing after it was created", want.Name)
		}
	}
	return keys, nil
}

// missing returns the manifest titles a section does not hold yet.
func (s *seeder) missing(ctx context.Context, srv server, key, name string) ([]string, error) {
	var out struct {
		MediaContainer struct {
			Metadata []struct {
				Title string `json:"title"`
			} `json:"Metadata"`
		} `json:"MediaContainer"`
	}
	if err := srv.do(ctx, s, "list section", http.MethodGet, "/library/sections/"+key+"/all", nil, &out); err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, m := range out.MediaContainer.Metadata {
		have[m.Title] = true
	}
	var missing []string
	for _, want := range s.manifest.Sections {
		if want.Name != name {
			continue
		}
		for _, it := range want.Items {
			if !have[it.Title] {
				missing = append(missing, it.Title)
			}
		}
	}
	return missing, nil
}

// cleanUp deletes collections and playlists that write tests left behind:
// named with testPrefix and older than staleAfter. Nothing else.
func (s *seeder) cleanUp(ctx context.Context, srv server) error {
	cutoff := s.clock.Now().Add(-staleAfter)
	stale := func(title string, added time.Time) bool {
		return strings.HasPrefix(title, testPrefix) && !added.IsZero() && added.Before(cutoff)
	}
	sections, err := srv.pms.Sections(ctx)
	if err != nil {
		return err
	}
	deleted := 0
	for _, sec := range sections {
		cols, err := srv.pms.Collections(ctx, sec.Key)
		if err != nil {
			return err
		}
		for _, c := range cols {
			if !stale(c.Title, c.AddedAt) {
				continue
			}
			if err := srv.pms.DeleteCollection(ctx, c.RatingKey); err != nil {
				return err
			}
			s.log.Info("deleted stale test collection", "title", c.Title)
			deleted++
		}
	}
	pls, err := srv.pms.Playlists(ctx)
	if err != nil {
		return err
	}
	for _, p := range pls {
		if !stale(p.Title, p.AddedAt) {
			continue
		}
		if err := srv.pms.DeletePlaylist(ctx, p.RatingKey); err != nil {
			return err
		}
		s.log.Info("deleted stale test playlist", "title", p.Title)
		deleted++
	}
	s.log.Info("cleanup done", "deleted", deleted)
	return nil
}

// do sends one library admin call the product's Plex client does not
// make. The token goes in a header, never in the URL.
func (srv server) do(ctx context.Context, s *seeder, op, method, path string, q url.Values, out any) error {
	u := srv.base.JoinPath(path) //nolint:gosec // G125: paths are literals plus section keys the test server itself returned
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return fmt.Errorf("plex %s: %w", op, err)
	}
	req.Header.Set("X-Plex-Token", srv.token)
	req.Header.Set("X-Plex-Client-Identifier", s.id.ClientIdentifier)
	req.Header.Set("X-Plex-Product", s.id.Product)
	req.Header.Set("Accept", "application/json")
	resp, err := s.hc.Do(req)
	if err != nil {
		return fmt.Errorf("plex %s: %w", op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("plex %s: status %d", op, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("plex %s: decode: %w", op, err)
	}
	return nil
}
