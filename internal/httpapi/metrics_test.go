package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
	"github.com/SilmarilSoftware/mithrandir/internal/metrics/metricstest"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// metricsHandler serves m with metrics on and, when token is set, that
// token's hash stored.
func metricsHandler(m *metrics.Metrics, token string, trusted ...netip.Prefix) http.Handler {
	settings := store.MetricsSettings{Enabled: true}
	if token != "" {
		settings.TokenHash = hashMetricsToken(token)
	}
	return New(Deps{
		NewID:           func() string { return "req" },
		Logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics:         m,
		MetricsSettings: settings,
		Limits:          &Limits{TrustedProxies: trusted},
	})
}

func scrapeStatus(h http.Handler, remote, authorization string) int {
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.RemoteAddr = remote
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestMetricsAccess(t *testing.T) {
	proxy := netip.MustParsePrefix("10.0.0.0/8")
	tests := []struct {
		name          string
		metrics       *metrics.Metrics
		token         string
		remote        string
		authorization string
		want          int
	}{
		{"disabled", nil, "", "127.0.0.1:5000", "", http.StatusNotFound},
		{"token: missing", metrics.New("dev", metrics.Gauges{}, nil), "s3cret", "127.0.0.1:5000", "", http.StatusUnauthorized},
		{"token: wrong", metrics.New("dev", metrics.Gauges{}, nil), "s3cret", "127.0.0.1:5000", "Bearer nope", http.StatusUnauthorized},
		{"token: not bearer", metrics.New("dev", metrics.Gauges{}, nil), "s3cret", "127.0.0.1:5000", "Basic s3cret", http.StatusUnauthorized},
		{"token: right, from anywhere", metrics.New("dev", metrics.Gauges{}, nil), "s3cret", "203.0.113.9:5000", "Bearer s3cret", http.StatusOK},
		{"no token: loopback", metrics.New("dev", metrics.Gauges{}, nil), "", "127.0.0.1:5000", "", http.StatusOK},
		{"no token: IPv6 loopback", metrics.New("dev", metrics.Gauges{}, nil), "", "[::1]:5000", "", http.StatusOK},
		{"no token: trusted proxy", metrics.New("dev", metrics.Gauges{}, nil), "", "10.1.2.3:5000", "", http.StatusOK},
		{"no token: anyone else", metrics.New("dev", metrics.Gauges{}, nil), "", "203.0.113.9:5000", "", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := metricsHandler(tt.metrics, tt.token, proxy)
			if got := scrapeStatus(h, tt.remote, tt.authorization); got != tt.want {
				t.Errorf("GET /metrics = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestMetricsNoTokenRefusesAClientForwardedByATrustedProxy(t *testing.T) {
	h := metricsHandler(metrics.New("dev", metrics.Gauges{}, nil), "", netip.MustParsePrefix("10.0.0.0/8"))
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.RemoteAddr = "10.1.2.3:5000"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /metrics from the internet through the proxy = %d, want 404", rec.Code)
	}
}

func TestMetricsIsNotInTheOpenAPIDocument(t *testing.T) {
	doc, err := OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(doc), `"/metrics"`) {
		t.Error("the OpenAPI document lists /metrics")
	}
}

func TestRequestsMoveTheCounterByRoutePattern(t *testing.T) {
	m := metrics.New("dev", metrics.Gauges{}, nil)
	srv := httptest.NewServer(metricsHandler(m, ""))
	t.Cleanup(srv.Close)
	for _, path := range []string{"/healthz", "/healthz", "/api/v1/libraries/lib-7f3a/items/item-99"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}

	fams := metricstest.Scrape(t, m.Handler())
	if got := metricstest.Value(fams, "mithrandir_http_requests_total", map[string]string{"route": "/healthz", "method": "GET", "code": "200"}); got != 2 {
		t.Errorf("requests to /healthz = %v, want 2", got)
	}
	item := map[string]string{"route": "/api/v1/libraries/{id}/items/{itemId}", "method": "GET", "code": "401"}
	if got := metricstest.Value(fams, "mithrandir_http_requests_total", item); got != 1 {
		t.Errorf("requests to the item route = %v, want 1", got)
	}
	for _, name := range []string{"mithrandir_http_requests_total", "mithrandir_http_request_duration_seconds"} {
		for _, route := range metricstest.LabelValues(fams, name, "route") {
			if strings.Contains(route, "lib-7f3a") || strings.Contains(route, "item-99") {
				t.Errorf("%s has route label %q; want the pattern, not the raw path", name, route)
			}
		}
	}
	if routes := metricstest.LabelValues(fams, "mithrandir_http_requests_total", "route"); !slices.Contains(routes, "/healthz") {
		t.Errorf("routes = %v, want /healthz", routes)
	}
}

func TestUnmatchedPathsShareOneRouteLabel(t *testing.T) {
	m := metrics.New("dev", metrics.Gauges{}, nil)
	h := metricsHandler(m, "")
	for _, path := range []string{"/no/such/page-1", "/no/such/page-2"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
	fams := metricstest.Scrape(t, m.Handler())
	routes := metricstest.LabelValues(fams, "mithrandir_http_requests_total", "route")
	if !slices.Equal(routes, []string{unmatchedRoute}) {
		t.Errorf("routes = %v, want only %q", routes, unmatchedRoute)
	}
}
