package telemetry_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/SilmarilSoftware/mithrandir/internal/telemetry"
	"github.com/SilmarilSoftware/mithrandir/internal/telemetry/telemetrytest"
)

func TestNoEndpointBuildsNothing(t *testing.T) {
	tel, err := telemetry.New(context.Background(), telemetry.Options{})
	if err != nil || tel != nil {
		t.Fatalf("New = %v, %v; want nil, nil", tel, err)
	}
	stdout := slog.New(slog.DiscardHandler)
	if tel.Logger(stdout) != stdout {
		t.Error("Logger without an endpoint is not the stdout logger")
	}
	_, span := tel.Tracer().Start(context.Background(), "x")
	if span.IsRecording() {
		t.Error("span records without an endpoint")
	}
	span.End()
	if err := tel.ExportMetrics(context.Background(), prometheus.NewRegistry()); err != nil {
		t.Errorf("ExportMetrics = %v", err)
	}
	if err := tel.Shutdown(context.Background()); err != nil {
		t.Errorf("Shutdown = %v", err)
	}
}

func TestExportsSpansLogsAndMetricsOnShutdown(t *testing.T) {
	ctx := context.Background()
	recv := telemetrytest.Start(t)
	reg := prometheus.NewRegistry()
	c := prometheus.NewCounter(prometheus.CounterOpts{Name: "mithrandir_test_total", Help: "test"})
	reg.MustRegister(c)
	c.Inc()
	tel, err := telemetry.New(ctx, telemetry.Options{Endpoint: recv.URL + "/", Version: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tel.ExportMetrics(ctx, reg); err != nil {
		t.Fatal(err)
	}
	plex := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	defer plex.Close()
	client := &http.Client{Transport: telemetry.Transport(http.DefaultTransport, tel.Tracer(), "plex")}

	spanCtx, span := tel.Tracer().Start(ctx, "job test")
	req, _ := http.NewRequestWithContext(spanCtx, http.MethodGet, plex.URL+"/library?X-Plex-Token=secret", nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	span.End()
	tel.Logger(slog.New(slog.DiscardHandler)).InfoContext(ctx, "hello otlp")
	if err := tel.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown = %v", err)
	}

	spans := recv.Spans()
	names := make([]string, 0, len(spans))
	for _, s := range spans {
		names = append(names, s.Name)
		if s.Name == "plex GET" {
			if s.Attrs["http.response.status_code"] != "418" {
				t.Errorf("plex span attributes = %v, want the status code", s.Attrs)
			}
			for k, v := range s.Attrs {
				if v == "secret" || k == "url.full" {
					t.Errorf("plex span carries %s=%q", k, v)
				}
			}
		}
	}
	for _, want := range []string{"job test", "plex GET"} {
		if !slices.Contains(names, want) {
			t.Errorf("spans = %v, want %q", names, want)
		}
	}
	if !slices.Contains(recv.Logs(), "hello otlp") {
		t.Errorf("logs = %v, want hello otlp", recv.Logs())
	}
	if !slices.Contains(recv.Metrics(), "mithrandir_test_total") {
		t.Errorf("metrics = %v, want mithrandir_test_total", recv.Metrics())
	}
}
