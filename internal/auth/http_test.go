package auth

import (
	"net/http"
	"testing"
	"time"
)

func TestCookieAttributes(t *testing.T) {
	exp := time.Date(2027, 2, 21, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		origin                string
		session, signIn, path string
		secure                bool
	}{
		{"https://mithrandir.example", "__Host-mithrandir_session", "__Host-mithrandir_signin", "/", true},
		// Browsers drop a Secure cookie on a plain-HTTP LAN address.
		{"http://127.0.0.1:8080", "mithrandir_session", "mithrandir_signin", "/api/v1/auth/plex", false},
		{"http://192.168.1.10:8080", "mithrandir_session", "mithrandir_signin", "/api/v1/auth/plex", false},
		{"http://tower.local:8080", "mithrandir_session", "mithrandir_signin", "/api/v1/auth/plex", false},
		// Plain HTTP on a public name is never an address; keep Secure.
		{"http://mithrandir.example", "mithrandir_session", "mithrandir_signin", "/api/v1/auth/plex", true},
		{"", "mithrandir_session", "mithrandir_signin", "/api/v1/auth/plex", true},
	}
	for _, tt := range tests {
		t.Run(tt.origin, func(t *testing.T) {
			cs := NewCookies(tt.origin)
			c := cs.Session("tok", exp)
			if c.Name != tt.session || c.Value != "tok" || c.Path != "/" || !c.Expires.Equal(exp) ||
				!c.HttpOnly || c.Secure != tt.secure || c.SameSite != http.SameSiteLaxMode || c.Domain != "" {
				t.Errorf("Session = %+v, want %s; HttpOnly; Secure %v; SameSite=Lax on / until %v", c, tt.session, tt.secure, exp)
			}
			s := cs.SignIn("state", exp)
			if s.Name != tt.signIn || s.Path != tt.path || !s.HttpOnly || s.Secure != tt.secure || s.Domain != "" {
				t.Errorf("SignIn = %+v, want %s on %s, Secure %v", s, tt.signIn, tt.path, tt.secure)
			}
			// A cleared cookie the browser drops would never clear anything.
			for _, c := range append(cs.ClearedSession(), cs.ClearedSignIn()...) {
				if c.MaxAge >= 0 || c.Value != "" || !c.HttpOnly || c.Secure != tt.secure || c.SameSite != http.SameSiteLaxMode {
					t.Errorf("cleared cookie = %+v, want Secure %v", c, tt.secure)
				}
			}
		})
	}
}

func TestPrefixedCookiesClearThePlainNames(t *testing.T) {
	cs := NewCookies("https://mithrandir.example")
	names := func(cs []http.Cookie) map[string]string {
		out := map[string]string{}
		for _, c := range cs {
			out[c.Name] = c.Path
		}
		return out
	}
	if got := names(cs.ClearedSession()); got[CookieName] != "/" || got[HostPrefix+CookieName] != "/" {
		t.Errorf("ClearedSession names = %v, want both session names on /", got)
	}
	if got := names(cs.ClearedSignIn()); got[SignInCookieName] != "/api/v1/auth/plex" || got[HostPrefix+SignInCookieName] != "/" {
		t.Errorf("ClearedSignIn names = %v, want the plain one on its old path", got)
	}
	signedIn := cs.SignedIn("tok", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	var session, plainCleared bool
	for _, c := range signedIn {
		session = session || (c.Name == HostPrefix+CookieName && c.Value == "tok")
		plainCleared = plainCleared || (c.Name == CookieName && c.MaxAge < 0)
	}
	if !session || !plainCleared {
		t.Errorf("SignedIn = %+v, want the prefixed session set and the plain one cleared", signedIn)
	}
	if got := len(NewCookies("http://m.example").ClearedSession()); got != 1 {
		t.Errorf("plain ClearedSession has %d cookies, want 1", got)
	}
}

func TestOrigin(t *testing.T) {
	tests := map[string]string{
		"https://Mithrandir.Example/app/": "https://mithrandir.example",
		"https://m.example:8443":          "https://m.example:8443",
		"http://127.0.0.1:8080":           "http://127.0.0.1:8080",
		"https://m.example:443/":          "https://m.example",
		"http://m.example:80":             "http://m.example",
		"https://[::1]:443":               "https://[::1]",
		"http://m.example:443":            "http://m.example:443",
		"":                                "",
		"not a url":                       "",
	}
	for in, want := range tests {
		if got := Origin(in); got != want {
			t.Errorf("Origin(%q) = %q, want %q", in, got, want)
		}
	}
}
