package httpapi

import (
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/web"
)

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	t.Parallel()
	shell := fstest.MapFS{
		"index.html":                {Data: []byte("<!doctype html><title>Mithrandir</title>")},
		"_app/immutable/entry.js":   {Data: []byte("console.log(1)")},
		"_app/immutable/font.woff2": {Data: []byte("wOF2")},
	}
	for _, tt := range []struct {
		name, origin string
		wantHSTS     string
	}{
		{"https", testOrigin, "max-age=31536000"},
		{"http", "http://127.0.0.1:8080", ""},
		{"demo", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
			if err != nil {
				t.Fatal(err)
			}
			e := newAuthEnvDeps(t, tt.origin, fx, func(d *Deps) { d.Web = web.Handler(shell) })
			s := e.signIn(t, "plex-a", store.RoleMember)
			for _, path := range []string{"/api/v1/version", "/api/v1/auth/session", "/", "/library", "/_app/immutable/entry.js", "/api/v1/missing"} {
				resp, _ := e.getRaw(t, path, s.Token)
				h := resp.Header
				for name, want := range map[string]string{
					"X-Content-Type-Options":    "nosniff",
					"Referrer-Policy":           "same-origin",
					"X-Frame-Options":           "DENY",
					"Content-Security-Policy":   "frame-ancestors 'none'",
					"Strict-Transport-Security": tt.wantHSTS,
				} {
					if got := h.Get(name); got != want {
						t.Errorf("GET %s (%d): %s = %q, want %q", path, resp.StatusCode, name, got, want)
					}
				}
			}
		})
	}
}

// A request with only a plain-named session cookie, once the public URL is
// HTTPS, is signed out: 401, with that cookie cleared, so it never lingers.
func TestPlainSessionCookieSignsOutCleanly(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	s := e.signIn(t, "plex-a", store.RoleMember)
	for _, rq := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/auth/session"},
		{http.MethodPost, "/api/v1/auth/logout"},
	} {
		r, err := http.NewRequest(rq.method, e.srv.URL+rq.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", testOrigin)
		r.Header.Set(auth.CSRFHeader, s.CSRFToken)
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: s.Token})
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s with the plain cookie = %d, want 401", rq.method, rq.path, resp.StatusCode)
		}
		cleared := false
		for _, c := range resp.Cookies() {
			cleared = cleared || (c.Name == auth.CookieName && c.Value == "" && c.MaxAge < 0 && c.Path == "/")
		}
		if !cleared {
			t.Errorf("%s %s cookies = %v, want the plain session cookie cleared", rq.method, rq.path, resp.Cookies())
		}
	}

	// Logging out with the current cookie clears both names.
	resp, _ := e.do(t, req{method: http.MethodPost, path: "/api/v1/auth/logout", token: s.Token, origin: testOrigin, csrf: s.CSRFToken})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout = %d, want 204", resp.StatusCode)
	}
	cleared := map[string]bool{}
	for _, c := range resp.Cookies() {
		cleared[c.Name] = c.MaxAge < 0 && c.Value == ""
	}
	if !cleared[auth.CookieName] || !cleared[auth.HostPrefix+auth.CookieName] {
		t.Errorf("logout cookies = %v, want both session names cleared", resp.Cookies())
	}
}
