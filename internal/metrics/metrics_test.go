package metrics_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
	"github.com/SilmarilSoftware/mithrandir/internal/metrics/metricstest"
)

func TestObservationsMoveTheirSeries(t *testing.T) {
	m := metrics.New("v1.2.3", metrics.Gauges{
		JobsQueued: func(context.Context) (map[string]int64, error) { return map[string]int64{"plex.sync": 2}, nil },
		IndexItems: func(context.Context) (map[string]int64, error) {
			return map[string]int64{"ready": 40, "pending": 3}, nil
		},
	}, nil)
	m.ObserveHTTP("/api/v1/libraries/{id}", "GET", 200, time.Millisecond)
	m.ObserveJob("plex.sync", "succeeded", time.Second)
	m.ObserveSync(3, 5, 1)
	m.ObserveAI("chat", "anthropic", 120, 30, 100, 20, true)
	m.ObserveAI("chat", "anthropic", 0, 0, 0, 0, false)

	fams := metricstest.Scrape(t, m.Handler())
	tests := []struct {
		name   string
		labels map[string]string
		want   float64
	}{
		{"mithrandir_http_requests_total", map[string]string{"route": "/api/v1/libraries/{id}", "method": "GET", "code": "200"}, 1},
		{"mithrandir_http_request_duration_seconds", map[string]string{"route": "/api/v1/libraries/{id}"}, 1},
		{"mithrandir_jobs_total", map[string]string{"type": "plex.sync", "outcome": "succeeded"}, 1},
		{"mithrandir_job_duration_seconds", map[string]string{"type": "plex.sync"}, 1},
		{"mithrandir_jobs_queued", map[string]string{"type": "plex.sync"}, 2},
		{"mithrandir_sync_items", map[string]string{"change": "added"}, 3},
		{"mithrandir_sync_items", map[string]string{"change": "updated"}, 5},
		{"mithrandir_sync_items", map[string]string{"change": "removed"}, 1},
		{"mithrandir_ai_requests_total", map[string]string{"role": "chat", "provider_kind": "anthropic", "outcome": "ok"}, 1},
		{"mithrandir_ai_requests_total", map[string]string{"role": "chat", "provider_kind": "anthropic", "outcome": "error"}, 1},
		{"mithrandir_ai_tokens_total", map[string]string{"role": "chat", "direction": "input"}, 120},
		{"mithrandir_ai_tokens_total", map[string]string{"role": "chat", "direction": "output"}, 30},
		{"mithrandir_ai_tokens_total", map[string]string{"role": "chat", "direction": "cache_read"}, 100},
		{"mithrandir_ai_tokens_total", map[string]string{"role": "chat", "direction": "cache_write"}, 20},
		{"mithrandir_index_items", map[string]string{"state": "ready"}, 40},
		{"mithrandir_index_items", map[string]string{"state": "pending"}, 3},
		{"mithrandir_build_info", map[string]string{"version": "v1.2.3"}, 1},
	}
	for _, tt := range tests {
		if got := metricstest.Value(fams, tt.name, tt.labels); got != tt.want {
			t.Errorf("%s%v = %v, want %v", tt.name, tt.labels, got, tt.want)
		}
	}
	for _, name := range []string{"go_goroutines", "process_start_time_seconds"} {
		if fams[name] == nil {
			t.Errorf("scrape has no %s; want the Go and process collectors", name)
		}
	}
}

func TestAFailedGaugeReadLeavesTheGaugeOut(t *testing.T) {
	m := metrics.New("dev", metrics.Gauges{
		JobsQueued: func(context.Context) (map[string]int64, error) { return nil, errors.New("database is locked") },
	}, nil)
	fams := metricstest.Scrape(t, m.Handler())
	if fams["mithrandir_jobs_queued"] != nil {
		t.Error("scrape has mithrandir_jobs_queued after a failed read")
	}
	if fams["mithrandir_build_info"] == nil {
		t.Error("a failed gauge read failed the whole scrape")
	}
}

func TestNilMetricsRecordNothing(t *testing.T) {
	var m *metrics.Metrics
	m.ObserveHTTP("/", "GET", 200, 0)
	m.ObserveJob("t", "succeeded", 0)
	m.ObserveSync(1, 1, 1)
	m.ObserveAI("chat", "ollama", 1, 1, 0, 0, true)
	if m.Handler() != nil {
		t.Error("nil metrics have a handler")
	}
}
