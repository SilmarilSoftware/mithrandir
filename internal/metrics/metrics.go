// Package metrics holds the Prometheus metrics served at /metrics. It keeps
// its own registry, never the global one. Labels are low-cardinality only:
// route patterns, job types, outcomes, roles and provider types, never a
// user, title, raw path, prompt or token (docs/adr/0018).
//
// A nil *Metrics is valid and records nothing, so the app wires the same
// hooks whether metrics are on or off.
package metrics

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Gauges read the levels that are counted at scrape time from the store.
// A nil func leaves its gauge out.
type Gauges struct {
	// JobsQueued counts queued jobs by type.
	JobsQueued func(ctx context.Context) (map[string]int64, error)
	// IndexItems counts semantic index items by state.
	IndexItems func(ctx context.Context) (map[string]int64, error)
}

// Metrics records the app's metrics in its own registry.
type Metrics struct {
	reg          *prometheus.Registry
	httpRequests *prometheus.CounterVec
	httpDuration *prometheus.HistogramVec
	jobs         *prometheus.CounterVec
	jobDuration  *prometheus.HistogramVec
	syncItems    *prometheus.CounterVec
	aiRequests   *prometheus.CounterVec
	aiTokens     *prometheus.CounterVec
}

// New returns metrics for the given build version, with the Go and process
// collectors and the scrape-time gauges in g. A failed gauge read is logged
// to log and leaves that gauge out of the scrape.
func New(version string, g Gauges, log *slog.Logger) *Metrics {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	m := &Metrics{
		reg: prometheus.NewRegistry(),
		httpRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mithrandir_http_requests_total", Help: "HTTP requests by route pattern, method and status code.",
		}, []string{"route", "method", "code"}),
		httpDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "mithrandir_http_request_duration_seconds", Help: "HTTP request duration by route pattern.",
			Buckets: prometheus.DefBuckets,
		}, []string{"route"}),
		jobs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mithrandir_jobs_total", Help: "Job attempts by type and outcome.",
		}, []string{"type", "outcome"}),
		jobDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "mithrandir_job_duration_seconds", Help: "Job attempt duration by type.",
			Buckets: []float64{0.1, 0.5, 1, 5, 15, 60, 300, 900, 3600},
		}, []string{"type"}),
		syncItems: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mithrandir_sync_items", Help: "Library items each sync added, updated or removed.",
		}, []string{"change"}),
		aiRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mithrandir_ai_requests_total", Help: "Model calls by role, provider type and outcome.",
		}, []string{"role", "provider_kind", "outcome"}),
		aiTokens: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mithrandir_ai_tokens_total", Help: "Model tokens by role, provider type and direction. cache_read and cache_write are the part of input read from and written to the prompt cache.",
		}, []string{"role", "provider_kind", "direction"}),
	}
	buildInfo := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "mithrandir_build_info", Help: "Always 1, labelled with the build version.",
	}, []string{"version"})
	buildInfo.WithLabelValues(version).Set(1)
	m.reg.MustRegister(
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.httpRequests, m.httpDuration, m.jobs, m.jobDuration, m.syncItems, m.aiRequests, m.aiTokens, buildInfo,
	)
	if g.JobsQueued != nil {
		m.reg.MustRegister(levels{name: "mithrandir_jobs_queued", desc: prometheus.NewDesc("mithrandir_jobs_queued", "Queued jobs by type.", []string{"type"}, nil), read: g.JobsQueued, log: log})
	}
	if g.IndexItems != nil {
		m.reg.MustRegister(levels{name: "mithrandir_index_items", desc: prometheus.NewDesc("mithrandir_index_items", "Semantic index items by state.", []string{"state"}, nil), read: g.IndexItems, log: log})
	}
	return m
}

// Handler serves the registry in the Prometheus text format. A nil
// *Metrics has no handler.
func (m *Metrics) Handler() http.Handler {
	if m == nil {
		return nil
	}
	return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{})
}

// Gatherer is the registry, for the OTLP exporter. A nil *Metrics has none.
func (m *Metrics) Gatherer() prometheus.Gatherer {
	if m == nil {
		return nil
	}
	return m.reg
}

// ObserveHTTP records one request. route is the matched route pattern.
func (m *Metrics) ObserveHTTP(route, method string, code int, d time.Duration) {
	if m == nil {
		return
	}
	m.httpRequests.WithLabelValues(route, method, strconv.Itoa(code)).Inc()
	m.httpDuration.WithLabelValues(route).Observe(d.Seconds())
}

// ObserveJob records one job attempt and how long it ran.
func (m *Metrics) ObserveJob(jobType, outcome string, d time.Duration) {
	if m == nil {
		return
	}
	m.jobs.WithLabelValues(jobType, outcome).Inc()
	m.jobDuration.WithLabelValues(jobType).Observe(d.Seconds())
}

// ObserveSync records the items one sync added, updated and removed.
func (m *Metrics) ObserveSync(added, updated, removed int64) {
	if m == nil {
		return
	}
	m.syncItems.WithLabelValues("added").Add(float64(added))
	m.syncItems.WithLabelValues("updated").Add(float64(updated))
	m.syncItems.WithLabelValues("removed").Add(float64(removed))
}

// ObserveAI records one model call: its role, the provider's type, the
// tokens it used and whether it succeeded. cacheRead and cacheWrite are the
// part of inputTokens read from and written to the host's prompt cache.
func (m *Metrics) ObserveAI(role, providerKind string, inputTokens, outputTokens, cacheRead, cacheWrite int, ok bool) {
	if m == nil {
		return
	}
	outcome := "ok"
	if !ok {
		outcome = "error"
	}
	m.aiRequests.WithLabelValues(role, providerKind, outcome).Inc()
	m.aiTokens.WithLabelValues(role, providerKind, "input").Add(float64(max(inputTokens, 0)))
	m.aiTokens.WithLabelValues(role, providerKind, "output").Add(float64(max(outputTokens, 0)))
	m.aiTokens.WithLabelValues(role, providerKind, "cache_read").Add(float64(max(cacheRead, 0)))
	m.aiTokens.WithLabelValues(role, providerKind, "cache_write").Add(float64(max(cacheWrite, 0)))
}

// scrapeTimeout bounds a gauge's store read during a scrape.
const scrapeTimeout = 5 * time.Second

// levels is a gauge with one label whose values are read at scrape time.
type levels struct {
	name string
	desc *prometheus.Desc
	read func(ctx context.Context) (map[string]int64, error)
	log  *slog.Logger
}

func (l levels) Describe(ch chan<- *prometheus.Desc) { ch <- l.desc }

func (l levels) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), scrapeTimeout)
	defer cancel()
	counts, err := l.read(ctx)
	if err != nil {
		l.log.WarnContext(ctx, "read metric", "metric", l.name, "err", err)
		return
	}
	for label, n := range counts {
		ch <- prometheus.MustNewConstMetric(l.desc, prometheus.GaugeValue, float64(n), label)
	}
}
