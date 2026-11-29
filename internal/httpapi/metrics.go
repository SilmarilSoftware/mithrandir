package httpapi

import (
	"crypto/subtle"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
)

// MetricsPath serves the Prometheus metrics when they are on. It is outside
// sign-in, CSRF and the tenancy scope, and outside the OpenAPI document.
const MetricsPath = "/metrics"

// unmatchedRoute labels requests no route matched, such as the web UI's
// pages, so a raw path never becomes a label.
const unmatchedRoute = "unmatched"

// serveMetrics answers /metrics: 404 when metrics are off; with a token,
// 401 unless the request carries it as a bearer token; without one, 404
// unless the client is loopback or a trusted proxy.
func serveMetrics(m *metrics.Metrics, token string, trusted []netip.Prefix) http.HandlerFunc {
	h := m.Handler()
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case h == nil:
			http.NotFound(w, r)
			return
		case token != "":
			got, ok := bearer(r)
			if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
				http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
				return
			}
		case !localClient(clientAddr(r.Context()), trusted):
			http.NotFound(w, r)
			return
		}
		h.ServeHTTP(w, r)
	}
}

func bearer(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	v := r.Header.Get("Authorization")
	if len(v) <= len(prefix) || !strings.EqualFold(v[:len(prefix)], prefix) {
		return "", false
	}
	return v[len(prefix):], true
}

func localClient(a netip.Addr, trusted []netip.Prefix) bool {
	if !a.IsValid() {
		return false
	}
	if a.IsLoopback() {
		return true
	}
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// observe records every request in m by its chi route pattern, method and
// status code, timed with now.
func observe(m *metrics.Metrics, now func() time.Time) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if m == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := now()
			sw := &statusWriter{ResponseWriter: w}
			defer func() {
				route := unmatchedRoute
				if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
					route = rc.RoutePattern()
				}
				m.ObserveHTTP(route, methodLabel(r.Method), sw.code(), now().Sub(start))
			}()
			next.ServeHTTP(sw, r)
		})
	}
}

// methodLabel keeps the method label to the standard methods, since a
// client can send any token as a method.
func methodLabel(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		return m
	}
	return "OTHER"
}

// statusWriter remembers the status code. Unwrap lets the event stream and
// http.ResponseController reach the connection's flusher and deadlines.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) code() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}
