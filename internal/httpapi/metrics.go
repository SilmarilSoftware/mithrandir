package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// MetricsPath serves the Prometheus metrics when they are on. It is outside
// sign-in, CSRF and the tenancy scope, and outside the OpenAPI document.
const MetricsPath = "/metrics"

// unmatchedRoute labels requests no route matched, such as the web UI's
// pages, so a raw path never becomes a label.
const unmatchedRoute = "unmatched"

// metricsGate holds the metrics settings /metrics reads on every scrape. An
// admin's save writes the database and swaps the copy here, so a change needs
// no restart; mu orders the saves so the copy matches the last one written.
type metricsGate struct {
	mu  sync.Mutex
	cur atomic.Pointer[store.MetricsSettings]
}

func newMetricsGate(s store.MetricsSettings) *metricsGate {
	g := &metricsGate{}
	g.cur.Store(&s)
	return g
}

func (g *metricsGate) load() store.MetricsSettings { return *g.cur.Load() }

// save runs write while no other save runs, then swaps in what read returns.
func (g *metricsGate) save(write func() error, read func() (store.MetricsSettings, error)) (store.MetricsSettings, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := write(); err != nil {
		return store.MetricsSettings{}, err
	}
	s, err := read()
	if err != nil {
		return store.MetricsSettings{}, err
	}
	g.cur.Store(&s)
	return s, nil
}

// hashMetricsToken is what the database keeps of a metrics token.
func hashMetricsToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// serveMetrics answers /metrics by the settings in gate: 404 when metrics
// are off; with a token, 401 unless the request carries it as a bearer
// token; without one, 404 unless the client is loopback or a trusted proxy.
func serveMetrics(m *metrics.Metrics, gate *metricsGate, trusted []netip.Prefix) http.HandlerFunc {
	h := m.Handler()
	return func(w http.ResponseWriter, r *http.Request) {
		s := gate.load()
		switch {
		case h == nil || !s.Enabled:
			http.NotFound(w, r)
			return
		case s.TokenHash != nil:
			got, ok := bearer(r)
			if !ok || subtle.ConstantTimeCompare(hashMetricsToken(got), s.TokenHash) != 1 {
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
			defer func() { m.ObserveHTTP(routeLabel(r), methodLabel(r.Method), sw.code(), now().Sub(start)) }()
			next.ServeHTTP(sw, r)
		})
	}
}

// traceRequests records a server span for every request, named by its
// method and chi route pattern. It never records the raw path or query.
func traceRequests(t trace.Tracer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if t == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			method := methodLabel(r.Method)
			ctx, span := t.Start(r.Context(), method, trace.WithSpanKind(trace.SpanKindServer))
			sw := &statusWriter{ResponseWriter: w}
			defer func() {
				route := routeLabel(r)
				span.SetName(method + " " + route)
				span.SetAttributes(attribute.String("http.request.method", method), attribute.String("http.route", route),
					attribute.Int("http.response.status_code", sw.code()))
				if sw.code() >= http.StatusInternalServerError {
					span.SetStatus(codes.Error, "")
				}
				span.End()
			}()
			next.ServeHTTP(sw, r.WithContext(ctx))
		})
	}
}

// routeLabel is the chi route pattern r matched, or unmatchedRoute.
func routeLabel(r *http.Request) string {
	if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
		return rc.RoutePattern()
	}
	return unmatchedRoute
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
