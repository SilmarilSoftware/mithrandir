// Package telemetry exports traces, metrics and logs over OTLP/HTTP when an
// endpoint is configured (docs/adr/0018). With no endpoint it builds
// nothing: no exporter, no goroutine and no network.
//
// It never sets the OpenTelemetry globals, so a library that traces through
// them (Genkit puts prompts in its spans) exports nothing. Spans carry only
// the attributes this app sets: never a token, key, prompt or reply.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	otelprom "go.opentelemetry.io/contrib/bridges/prometheus"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// ShutdownTimeout bounds the final flush on exit.
const ShutdownTimeout = 5 * time.Second

// scope names the app's tracer and logger.
const scope = "github.com/SilmarilSoftware/mithrandir"

// Options configures the exporters.
type Options struct {
	// Endpoint is the OTLP/HTTP base URL, such as http://collector:4318.
	// The signal paths /v1/traces, /v1/metrics and /v1/logs are appended.
	// Empty turns export off.
	Endpoint string
	// Version is the build version, reported as service.version.
	Version string
}

// Telemetry holds the exporters. A nil *Telemetry is valid: its tracer
// records nothing, its logger is the one passed in, and Shutdown does
// nothing.
type Telemetry struct {
	base string
	res  *resource.Resource
	tp   *sdktrace.TracerProvider
	mp   *sdkmetric.MeterProvider
	lp   *sdklog.LoggerProvider
}

// New builds the exporters, or returns nil when o.Endpoint is empty.
// Nothing is sent until the first span, log record or metrics interval.
func New(ctx context.Context, o Options) (*Telemetry, error) {
	if o.Endpoint == "" {
		return nil, nil
	}
	base := strings.TrimRight(o.Endpoint, "/")
	res := resource.NewSchemaless(attribute.String("service.name", "mithrandir"), attribute.String("service.version", o.Version))
	te, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(base+"/v1/traces"))
	if err != nil {
		return nil, fmt.Errorf("otlp traces: %w", err)
	}
	le, err := otlploghttp.New(ctx, otlploghttp.WithEndpointURL(base+"/v1/logs"))
	if err != nil {
		return nil, fmt.Errorf("otlp logs: %w", err)
	}
	t := &Telemetry{
		base: base,
		res:  res,
		tp:   sdktrace.NewTracerProvider(sdktrace.WithBatcher(te), sdktrace.WithResource(res)),
		lp:   sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewBatchProcessor(le)), sdklog.WithResource(res)),
	}
	return t, nil
}

// ExportMetrics sends what g gathers on each interval and at shutdown, so
// the OTLP metrics are the /metrics series. Call it once, during startup.
func (t *Telemetry) ExportMetrics(ctx context.Context, g prometheus.Gatherer) error {
	if t == nil {
		return nil
	}
	me, err := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(t.base+"/v1/metrics"))
	if err != nil {
		return fmt.Errorf("otlp metrics: %w", err)
	}
	reader := sdkmetric.NewPeriodicReader(me, sdkmetric.WithProducer(otelprom.NewMetricProducer(otelprom.WithGatherer(g))))
	t.mp = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader), sdkmetric.WithResource(t.res))
	return nil
}

// Tracer returns the app's tracer.
func (t *Telemetry) Tracer() trace.Tracer {
	if t == nil {
		return noop.NewTracerProvider().Tracer(scope)
	}
	return t.tp.Tracer(scope)
}

// Logger returns stdout's logger, also sending each record over OTLP.
func (t *Telemetry) Logger(stdout *slog.Logger) *slog.Logger {
	if t == nil {
		return stdout
	}
	return slog.New(slog.NewMultiHandler(stdout.Handler(), otelslog.NewHandler(scope, otelslog.WithLoggerProvider(t.lp))))
}

// Shutdown flushes what is buffered and stops the exporters, giving up
// after ShutdownTimeout.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	if t == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ShutdownTimeout)
	defer cancel()
	errs := []error{t.tp.Shutdown(ctx), t.lp.Shutdown(ctx)}
	if t.mp != nil {
		errs = append(errs, t.mp.Shutdown(ctx))
	}
	return errors.Join(errs...)
}

// Transport traces each request rt sends as a client span named
// "<name> <method>", carrying only the method and status code: never the
// URL, which can hold a token.
func Transport(rt http.RoundTripper, tracer trace.Tracer, name string) http.RoundTripper {
	return roundTripper{rt: rt, tracer: tracer, name: name}
}

type roundTripper struct {
	rt     http.RoundTripper
	tracer trace.Tracer
	name   string
}

func (r roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, span := r.tracer.Start(req.Context(), r.name+" "+req.Method, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("http.request.method", req.Method)))
	defer span.End()
	resp, err := r.rt.RoundTrip(req.WithContext(ctx))
	if err != nil {
		span.SetStatus(codes.Error, "transport error")
		return resp, err
	}
	span.SetAttributes(attribute.Int("http.response.status_code", resp.StatusCode))
	if resp.StatusCode >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, "")
	}
	return resp, nil
}
