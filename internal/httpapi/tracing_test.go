package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
)

func TestRequestSpanIsNamedByRoute(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	h := New(Deps{
		NewID:  func() string { return "req" },
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Tracer: sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)).Tracer("test"),
	})
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz?token=s3cret", nil))

	spans := rec.Ended()
	if len(spans) != 1 || spans[0].Name() != "GET /healthz" {
		t.Fatalf("spans = %v, want one named GET /healthz", spans)
	}
	want := map[attribute.Key]string{"http.request.method": "GET", "http.route": "/healthz", "http.response.status_code": "200"}
	got := map[attribute.Key]string{}
	for _, kv := range spans[0].Attributes() {
		got[kv.Key] = kv.Value.String()
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("attribute %s = %q, want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("attributes = %v, want only %v", got, want)
	}
}

func TestMetricsTurnedOffAnswer404(t *testing.T) {
	// Metrics are recorded (OTLP export reads them) but not served.
	h := New(Deps{
		NewID:   func() string { return "req" },
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics: metrics.New("dev", metrics.Gauges{}, nil),
	})
	if got := scrapeStatus(h, "127.0.0.1:5000", ""); got != http.StatusNotFound {
		t.Errorf("GET /metrics = %d, want 404", got)
	}
}
