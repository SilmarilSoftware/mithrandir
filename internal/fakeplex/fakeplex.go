// Package fakeplex is an owned fake of plex.tv and a Plex Media Server, for
// tests and demo mode. It serves both from one http.Handler: the plex.tv
// routes under /api/v2 and the PMS routes at the root, so a client can point
// its plex.tv and server base URLs at the same address.
package fakeplex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Failure is an injected failure mode for one route.
type Failure int

const (
	// None clears an injected failure.
	None Failure = iota
	// Unauthorized answers 401 without doing anything.
	Unauthorized
	// Unavailable answers 503 without doing anything.
	Unavailable
	// TimeoutAfterWrite does the work and records the write, then never
	// answers until the client gives up.
	TimeoutAfterWrite
	// EndPagingEarly makes a paging route serve its first page, then answer
	// every later page with no items while still reporting the full total,
	// as a server whose listing breaks off mid-read would.
	EndPagingEarly
	// Forbidden answers 403 without doing anything, as Plex does when a
	// user who is not the server owner writes a collection.
	Forbidden
)

// Request is a recorded write request.
type Request struct {
	// Route is the matched pattern, such as "POST /api/v2/pins".
	Route  string
	Method string
	Path   string
	Query  url.Values
	Body   string
}

// Options configures a Fake.
type Options struct {
	// AutoAuthorize marks every PIN as signed in on its first poll, for demo
	// mode. Otherwise a test calls AuthorizePIN.
	AutoAuthorize bool
	// OnWrite, if set, is called after each write is recorded (with
	// TimeoutAfterWrite, once the work is done too).
	OnWrite func(Request)
	// Now is the clock for the time new collections and playlists are
	// made. Nil uses time.Now.
	Now func() time.Time
	// ScanDelay is how many listings of a section's items pass after a
	// refresh before the scan's items appear, as a scan takes time on a
	// real server. Zero applies a refresh at once.
	ScanDelay int
}

// Fake is the fake Plex. It is safe for concurrent use.
type Fake struct {
	fx   Fixture
	opts Options
	mux  *http.ServeMux

	// secMu guards fx.Sections and scans. Take it after mu, never before.
	secMu sync.RWMutex
	scans map[string]int
	// keys indexes movies by rating key: section and position in it. A
	// lookup builds it and a change to fx.Sections clears it.
	keys map[string][2]int
	// tv indexes the shows, which never change.
	tv tvIndex

	mu       sync.Mutex
	writes   []Request
	failures map[string]Failure
	pins     map[int64]*pin
	nextPIN  int64
	cols     map[string]*collection
	colOrder []string
	// nextKey is the next free rating key, for collections and playlists.
	nextKey int
	pls     map[string]*playlist
	plOrder []string
	nextPLI int
	photos  int
}

type pin struct {
	code string
	// token is the account token of whoever approved the PIN, or "".
	token string
}

// New returns a Fake serving fx.
func New(fx Fixture, opts Options) *Fake {
	// Sections change when a section is created or scanned; the caller's
	// fixture must not.
	fx.Sections = slices.Clone(fx.Sections)
	f := &Fake{fx: fx, opts: opts, mux: http.NewServeMux(), failures: map[string]Failure{}, pins: map[int64]*pin{}, scans: map[string]int{}}
	routes := map[string]http.HandlerFunc{
		"POST /api/v2/pins":                 f.createPIN,
		"GET /api/v2/pins/{id}":             f.getPIN,
		"GET /api/v2/user":                  f.user,
		"GET /api/v2/resources":             f.resources,
		"GET /identity":                     f.identity,
		"GET /servers/{machineID}/identity": f.sharedIdentity,
		"GET /library/sections":             f.sections,
		"POST /library/sections":            f.createSection,

		"GET /library/sections/{key}/refresh": f.refreshSection,

		"GET /library/sections/{key}/all":         f.movies,
		"GET /library/sections/{key}/collections": f.collections,
		"GET /library/metadata/{id}":              f.item,
		"GET /library/metadata/{id}/children":     f.tvChildren,
		"GET /library/metadata/{id}/allLeaves":    f.tvLeaves,
		"GET /library/collections/{id}/children":  f.collectionItems,
		"GET /photo/:/transcode":                  f.transcodePhoto,

		"POST /library/collections":                     f.createCollection,
		"PUT /library/collections/{id}/items":           f.addToCollection,
		"DELETE /library/collections/{id}/items/{item}": f.removeFromCollection,
		"DELETE /library/collections/{id}":              f.deleteCollection,
		"DELETE /library/metadata/{id}":                 f.deleteMetadata,

		"GET /playlists":                      f.playlists,
		"POST /playlists":                     f.createPlaylist,
		"GET /playlists/{id}":                 f.playlist,
		"DELETE /playlists/{id}":              f.deletePlaylist,
		"GET /playlists/{id}/items":           f.playlistItems,
		"PUT /playlists/{id}/items":           f.addToPlaylist,
		"DELETE /playlists/{id}/items/{item}": f.removeFromPlaylist,

		"GET /auth":  f.authPage,
		"POST /auth": f.approve,
	}
	f.tv = buildTV(f.fx.Sections) // Fixture playlists may hold episodes.
	f.initCollections()
	for pattern, h := range routes {
		f.mux.Handle(pattern, f.wrap(pattern, h))
	}
	return f
}

// ServeHTTP implements http.Handler.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) { f.mux.ServeHTTP(w, r) }

// Fail injects a failure on a route pattern such as "GET /identity". None
// clears it.
func (f *Fake) Fail(route string, failure Failure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if failure == None {
		delete(f.failures, route)
		return
	}
	f.failures[route] = failure
}

// Writes returns a copy of every recorded write, oldest first.
func (f *Fake) Writes() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.writes...)
}

// AuthorizePIN marks a PIN as signed in by the owner, as if they approved it
// on plex.tv.
func (f *Fake) AuthorizePIN(id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pins[id]
	if !ok {
		return fmt.Errorf("fakeplex: no PIN %d", id)
	}
	p.token = f.fx.User.AuthToken
	return nil
}

// account returns the owner or member whose account token this is.
func (f *Fake) account(token string) (User, bool) {
	if token != "" && token == f.fx.User.AuthToken {
		return f.fx.User, true
	}
	for _, m := range f.fx.Members {
		if token == m.AuthToken {
			return m, true
		}
	}
	return User{}, false
}

func (f *Fake) wrap(pattern string, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		failure := f.failures[pattern]
		f.mu.Unlock()
		switch failure {
		case Unauthorized:
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		case Unavailable:
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		case Forbidden:
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var req *Request
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			req = f.record(pattern, r)
		}
		if failure == TimeoutAfterWrite {
			h(discard{}, r)
			// Only now is the work done: a test that cancels from OnWrite
			// must find the write applied.
			f.notify(req)
			<-r.Context().Done()
			return
		}
		f.notify(req)
		h(w, r)
	})
}

func (f *Fake) notify(req *Request) {
	if req != nil && f.opts.OnWrite != nil {
		f.opts.OnWrite(*req)
	}
}

// discard is a ResponseWriter that drops the answer.
type discard struct{}

func (discard) Header() http.Header         { return http.Header{} }
func (discard) Write(b []byte) (int, error) { return len(b), nil }
func (discard) WriteHeader(int)             {}

// failing reports whether failure is injected on the route pattern.
func (f *Fake) failing(pattern string, failure Failure) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failures[pattern] == failure
}

func (f *Fake) record(pattern string, r *http.Request) *Request {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	// The handler may read the body too.
	r.Body = io.NopCloser(bytes.NewReader(body))
	req := Request{Route: pattern, Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Body: string(body)}
	f.mu.Lock()
	f.writes = append(f.writes, req)
	f.mu.Unlock()
	return &req
}

// pinJSON is the plex.tv PIN wire shape.
type pinJSON struct {
	ID        int64   `json:"id"`
	Code      string  `json:"code"`
	AuthToken *string `json:"authToken"`
	ExpiresIn int     `json:"expiresIn"`
}

func (f *Fake) createPIN(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	f.nextPIN++
	id := f.nextPIN
	p := &pin{code: fmt.Sprintf("FAKEPIN%04d", id)}
	f.pins[id] = p
	f.mu.Unlock()
	writeJSON(w, http.StatusCreated, pinJSON{ID: id, Code: p.code, ExpiresIn: 1800})
}

func (f *Fake) getPIN(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	f.mu.Lock()
	p, ok := f.pins[id]
	if ok && f.opts.AutoAuthorize && p.token == "" {
		p.token = f.fx.User.AuthToken
	}
	var resp pinJSON
	if ok {
		resp = pinJSON{ID: id, Code: p.code, ExpiresIn: 1800}
		if p.token != "" {
			token := p.token
			resp.AuthToken = &token
		}
	}
	f.mu.Unlock()
	if err != nil || !ok || r.URL.Query().Get("code") != p.code {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (f *Fake) user(w http.ResponseWriter, r *http.Request) {
	u, ok := f.account(requestToken(r))
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (f *Fake) resources(w http.ResponseWriter, r *http.Request) {
	u, ok := f.account(requestToken(r))
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// Every connection points back at this fake, which also serves the PMS.
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	root := scheme + "://" + r.Host
	conn := func(uri string, local, relay bool) map[string]any {
		return map[string]any{"protocol": scheme, "address": r.Host, "uri": uri, "local": local, "relay": relay}
	}
	if u.AuthToken != f.fx.User.AuthToken {
		// A member sees only the owner's server, shared with them.
		shared := f.fx.Server
		shared.Owned = false
		shared.AccessToken = u.ServerToken
		writeJSON(w, http.StatusOK, []map[string]any{resource(shared, conn(root, true, false))})
		return
	}
	out := []map[string]any{resource(f.fx.Server, conn(root, true, false))}
	for _, s := range f.fx.SharedServers {
		// A relay listed first, a stale local address that now answers as
		// the owned server, and the real remote address: a client that
		// checks identity and prefers direct endpoints picks the last.
		uri := root + "/servers/" + s.MachineIdentifier
		out = append(out, resource(s, conn(uri, false, true), conn(root, true, false), conn(uri, false, false)))
	}
	writeJSON(w, http.StatusOK, out)
}

func resource(s Server, conns ...map[string]any) map[string]any {
	return map[string]any{
		"name":             s.Name,
		"product":          "Plex Media Server",
		"productVersion":   s.Version,
		"clientIdentifier": s.MachineIdentifier,
		"provides":         "server",
		"accessToken":      s.AccessToken,
		"owned":            s.Owned,
		"connections":      conns,
	}
}

func (f *Fake) identity(w http.ResponseWriter, _ *http.Request) {
	writeIdentity(w, f.fx.Server)
}

func (f *Fake) sharedIdentity(w http.ResponseWriter, r *http.Request) {
	for _, s := range f.fx.SharedServers {
		if s.MachineIdentifier == r.PathValue("machineID") {
			writeIdentity(w, s)
			return
		}
	}
	http.Error(w, "not found", http.StatusNotFound)
}

func writeIdentity(w http.ResponseWriter, s Server) {
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{
		"size": 0, "machineIdentifier": s.MachineIdentifier, "version": s.Version,
	}})
}

func (f *Fake) sections(w http.ResponseWriter, r *http.Request) {
	if _, ok := f.reader(w, r); !ok {
		return
	}
	f.secMu.RLock()
	dirs := make([]map[string]any, 0, len(f.fx.Sections))
	for _, s := range f.fx.Sections {
		dirs = append(dirs, map[string]any{"key": s.Key, "title": s.Title, "type": s.Type})
	}
	f.secMu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": len(dirs), "Directory": dirs}})
}

// reader checks that X-Plex-Token (header or query) is a token for the
// server, the owner's or a member's, and returns that account. It answers
// 401 otherwise.
func (f *Fake) reader(w http.ResponseWriter, r *http.Request) (User, bool) {
	token := requestToken(r)
	if token != "" && token == f.fx.Server.AccessToken {
		return f.fx.User, true
	}
	for _, m := range f.fx.Members {
		if token == m.ServerToken {
			return m, true
		}
	}
	http.Error(w, "unauthorized", http.StatusUnauthorized)
	return User{}, false
}

// owner checks that the request carries the owner's server token. A
// member's token gets 403, as Plex refuses shared users collection writes.
func (f *Fake) owner(w http.ResponseWriter, r *http.Request) bool {
	u, ok := f.reader(w, r)
	if ok && u.ID != f.fx.User.ID {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return ok
}

func requestToken(r *http.Request) string {
	if got := r.Header.Get("X-Plex-Token"); got != "" {
		return got
	}
	return r.URL.Query().Get("X-Plex-Token")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
