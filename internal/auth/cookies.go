package auth

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/config"
)

// CookieName is the session cookie's name without the __Host- prefix.
const CookieName = "mithrandir_session"

// SignInCookieName is the sign-in state cookie's name without the __Host-
// prefix. It carries a sign-in's state between start and poll.
const SignInCookieName = "mithrandir_signin"

// HostPrefix is the cookie name prefix browsers accept only on a Secure
// cookie with Path=/ and no Domain, so a sibling subdomain cannot set it.
const HostPrefix = "__Host-"

// signInCookiePath limits the plain sign-in cookie to the sign-in routes. A
// __Host- cookie must use Path=/.
const signInCookiePath = "/api/v1/auth/plex"

// Cookies names and builds the session and sign-in cookies. When the public
// URL is HTTPS the names carry the __Host- prefix. A plain-named cookie left
// from before is then never read, only cleared, so an upgrade signs people
// out cleanly instead of trusting a cookie a sibling subdomain could set.
// On a plain-HTTP home network address the cookies drop Secure, which
// browsers would otherwise refuse to store there.
type Cookies struct {
	hostPrefixed bool
	insecure     bool
}

// NewCookies returns the cookies for a public origin such as
// "https://mithrandir.example". Empty or http origins keep the plain names,
// and an http origin whose host may use plain HTTP (config.PlainHTTPHost)
// also drops the Secure flag.
func NewCookies(publicOrigin string) Cookies {
	if strings.HasPrefix(publicOrigin, "https://") {
		return Cookies{hostPrefixed: true}
	}
	u, err := url.Parse(publicOrigin)
	insecure := err == nil && u.Scheme == "http" && config.PlainHTTPHost(u.Hostname())
	return Cookies{insecure: insecure}
}

// HostPrefixed reports whether the cookie names carry the __Host- prefix.
func (c Cookies) HostPrefixed() bool { return c.hostPrefixed }

// SessionName is the session cookie's name.
func (c Cookies) SessionName() string { return c.name(CookieName) }

// SignInName is the sign-in state cookie's name.
func (c Cookies) SignInName() string { return c.name(SignInCookieName) }

// Session is the cookie that carries a session token until the session's
// absolute expiry.
func (c Cookies) Session(token string, expires time.Time) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // G124: Secure is off only for plain-HTTP LAN installs (docs/architecture.md)
		Name: c.SessionName(), Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: !c.insecure, SameSite: http.SameSiteLaxMode,
	}
}

// ClearedSession removes the session cookie from the browser, and the
// plain-named one too when the names are prefixed.
func (c Cookies) ClearedSession() []http.Cookie {
	out := []http.Cookie{c.cleared(c.SessionName(), "/")}
	if c.hostPrefixed {
		out = append(out, c.cleared(CookieName, "/"))
	}
	return out
}

// SignIn carries a pending sign-in's state until it expires.
func (c Cookies) SignIn(state string, expires time.Time) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // G124: Secure is off only for plain-HTTP LAN installs (docs/architecture.md)
		Name: c.SignInName(), Value: state, Path: c.signInPath(), Expires: expires,
		HttpOnly: true, Secure: !c.insecure, SameSite: http.SameSiteLaxMode,
	}
}

// ClearedSignIn removes the sign-in state cookie, and the plain-named one
// too when the names are prefixed.
func (c Cookies) ClearedSignIn() []http.Cookie {
	out := []http.Cookie{c.cleared(c.SignInName(), c.signInPath())}
	if c.hostPrefixed {
		out = append(out, c.cleared(SignInCookieName, signInCookiePath))
	}
	return out
}

// SignedIn are the cookies a finished sign-in sets: the sign-in state is
// cleared, the session set, and any plain-named session cleared.
func (c Cookies) SignedIn(token string, expires time.Time) []http.Cookie {
	out := append(c.ClearedSignIn(), *c.Session(token, expires))
	if c.hostPrefixed {
		out = append(out, c.cleared(CookieName, "/"))
	}
	return out
}

// SignInState picks the sign-in state from the prefixed or the plain
// cookie, whichever this configuration uses.
func (c Cookies) SignInState(prefixed, plain string) string {
	if c.hostPrefixed {
		return prefixed
	}
	return plain
}

func (c Cookies) name(base string) string {
	if c.hostPrefixed {
		return HostPrefix + base
	}
	return base
}

func (c Cookies) signInPath() string {
	if c.hostPrefixed {
		return "/"
	}
	return signInCookiePath
}

// cleared removes a cookie. It carries the same Secure flag as the cookies
// it clears, since a browser drops a Secure cookie over plain HTTP.
func (c Cookies) cleared(name, path string) http.Cookie {
	return http.Cookie{ //nolint:gosec // G124: Secure is off only for plain-HTTP LAN installs (docs/architecture.md)
		Name: name, Value: "", Path: path, MaxAge: -1,
		HttpOnly: true, Secure: !c.insecure, SameSite: http.SameSiteLaxMode,
	}
}

// headerValues renders cookies as Set-Cookie header values.
func headerValues(cs []http.Cookie) []string {
	out := make([]string, len(cs))
	for i := range cs {
		out[i] = cs[i].String()
	}
	return out
}

// ClearedSessionHeader is a header that removes the session cookies, for an
// error that signs the person out.
func (c Cookies) ClearedSessionHeader() http.Header {
	return http.Header{"Set-Cookie": headerValues(c.ClearedSession())}
}

// ClearedSignInHeader is a header that removes the sign-in cookies, for an
// error that ends a sign-in.
func (c Cookies) ClearedSignInHeader() http.Header {
	return http.Header{"Set-Cookie": headerValues(c.ClearedSignIn())}
}
