package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// CookieName is the session cookie.
const CookieName = "mithrandir_session"

// CSRFHeader carries the session's CSRF token on unsafe requests.
const CSRFHeader = "X-CSRF-Token"

type ctxKey struct{}

// PrincipalFrom returns the principal RequireSession put in the context.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// SessionCookie is the cookie that carries a session token until the
// session's absolute expiry.
func SessionCookie(token string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name: CookieName, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
}

// ClearedCookie removes the session cookie from the browser.
func ClearedCookie() *http.Cookie {
	return &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
}

// RequireSession answers 401 unless the request's cookie names a live
// session, and puts the principal in the context. sessions is called per
// request so the router can be built before the app has a store.
func RequireSession(sessions func() *Sessions, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var token string
			if c, err := r.Cookie(CookieName); err == nil {
				token = c.Value
			}
			p, err := sessions().Authenticate(r.Context(), token)
			if errors.Is(err, ErrNoSession) {
				problem(w, http.StatusUnauthorized, "sign in to continue")
				return
			}
			if err != nil {
				logger.ErrorContext(r.Context(), "authenticate", "err", err)
				problem(w, http.StatusInternalServerError, "")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
		})
	}
}

// RequireCSRF answers 403 to an unsafe request without the session's CSRF
// token. It runs after RequireSession.
func RequireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !safeMethod(r.Method) {
			p, ok := PrincipalFrom(r.Context())
			if !ok || !p.ValidCSRF(r.Header.Get(CSRFHeader)) {
				problem(w, http.StatusForbidden, "missing or wrong CSRF token")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// RequireAdmin answers 404 to anyone but an admin, so admin routes look
// absent to members. It runs after RequireSession.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := PrincipalFrom(r.Context()); !ok || p.User.Role != store.RoleAdmin {
			problem(w, http.StatusNotFound, "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// CheckOrigin answers 403 to an unsafe request whose Origin header is not
// exactly allowed (scheme, host and port). An empty allowed origin, as in
// demo mode without a public URL, accepts an Origin whose host and port are
// the request's Host.
func CheckOrigin(allowed string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !safeMethod(r.Method) && !originAllowed(r, allowed) {
				problem(w, http.StatusForbidden, "cross-origin request refused")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Origin returns the scheme://host[:port] origin of a URL such as the
// configured public URL, or "" if it has none.
func Origin(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	scheme, host := strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	// Browsers leave a default port out of Origin, so drop it here too.
	if (scheme == "https" && u.Port() == "443") || (scheme == "http" && u.Port() == "80") {
		host = strings.ToLower(u.Hostname())
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	}
	return scheme + "://" + host
}

func originAllowed(r *http.Request, allowed string) bool {
	got := r.Header.Get("Origin")
	if got == "" || got == "null" {
		return false
	}
	if allowed != "" {
		return got == allowed
	}
	u, err := url.Parse(got)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func safeMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	}
	return false
}

// problem writes an RFC 9457 problem document like Huma's own errors.
func problem(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Title  string `json:"title"`
		Status int    `json:"status"`
		Detail string `json:"detail,omitempty"`
	}{http.StatusText(status), status, detail})
}
