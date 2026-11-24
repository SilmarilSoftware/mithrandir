package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func serve(t *testing.T, ready func(context.Context) error) *httptest.Server {
	t.Helper()
	n := 0
	srv := httptest.NewServer(New(Deps{
		Ready:  ready,
		NewID:  func() string { n++; return "req-" + string(rune('0'+n)) },
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}))
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string) (int, http.Header, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, resp.Header, body
}

func TestHealthz(t *testing.T) {
	srv := serve(t, func(context.Context) error { return errors.New("not ready") })
	status, _, body := get(t, srv.URL+"/healthz")
	if status != http.StatusOK || body["status"] != "ok" {
		t.Errorf("GET /healthz = %d %v, want 200 ok even when not ready", status, body)
	}
}

func TestReadyz(t *testing.T) {
	tests := []struct {
		name       string
		ready      error
		wantStatus int
	}{
		{"ready", nil, http.StatusOK},
		{"not ready", errors.New("migrations pending"), http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := serve(t, func(context.Context) error { return tt.ready })
			status, _, _ := get(t, srv.URL+"/readyz")
			if status != tt.wantStatus {
				t.Errorf("GET /readyz = %d, want %d", status, tt.wantStatus)
			}
		})
	}
}

func TestRequestIDComesFromTheInjectedGenerator(t *testing.T) {
	srv := serve(t, func(context.Context) error { return nil })
	_, h1, _ := get(t, srv.URL+"/healthz")
	_, h2, _ := get(t, srv.URL+"/healthz")
	if h1.Get("X-Request-Id") != "req-1" || h2.Get("X-Request-Id") != "req-2" {
		t.Errorf("request IDs = %q, %q, want req-1, req-2", h1.Get("X-Request-Id"), h2.Get("X-Request-Id"))
	}
}

func TestPanicsBecome500(t *testing.T) {
	srv := serve(t, func(context.Context) error { panic("boom") })
	status, _, _ := get(t, srv.URL+"/readyz")
	if status != http.StatusInternalServerError {
		t.Errorf("GET /readyz after a panic = %d, want 500", status)
	}
	if status, _, _ := get(t, srv.URL+"/healthz"); status != http.StatusOK {
		t.Errorf("server stopped answering after a panic: %d", status)
	}
}

func TestOpenAPIIsServedUnderAPIV1(t *testing.T) {
	srv := serve(t, func(context.Context) error { return nil })
	status, _, body := get(t, srv.URL+"/api/v1/openapi.json")
	if status != http.StatusOK || body["openapi"] == nil {
		t.Fatalf("GET /api/v1/openapi.json = %d", status)
	}
	paths, _ := body["paths"].(map[string]any)
	if paths["/healthz"] == nil || paths["/readyz"] == nil {
		t.Errorf("OpenAPI paths = %v, want /healthz and /readyz", paths)
	}
}

func TestVersion(t *testing.T) {
	srv := serve(t, func(context.Context) error { return nil })
	status, _, body := get(t, srv.URL+"/api/v1/version")
	if status != http.StatusOK || body["version"] != "dev" || body["commit"] != "none" {
		t.Errorf("GET /api/v1/version = %d %v, want 200 with version dev and commit none", status, body)
	}
}

func TestUnknownPathsGoToTheWebHandler(t *testing.T) {
	web := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"web":true}`)) })
	srv := httptest.NewServer(New(Deps{
		Ready:  func(context.Context) error { return nil },
		NewID:  func() string { return "id" },
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Web:    web,
	}))
	t.Cleanup(srv.Close)
	if _, _, body := get(t, srv.URL+"/libraries/1"); body["web"] != true {
		t.Errorf("GET /libraries/1 did not reach the web handler: %v", body)
	}
	if _, _, body := get(t, srv.URL+"/api/v1/version"); body["version"] == nil {
		t.Errorf("API route was shadowed by the web handler: %v", body)
	}
}

func TestDemoPlexAuthIsServedOnlyInDemoMode(t *testing.T) {
	web := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"web":true}`)) })
	demo := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"demo":true}`)) })
	tests := []struct {
		name string
		page http.Handler
		want string
	}{
		{"demo mode", demo, "demo"},
		{"otherwise the web app", nil, "web"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(New(Deps{
				Ready:        func(context.Context) error { return nil },
				NewID:        func() string { return "id" },
				Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
				Web:          web,
				DemoPlexAuth: tt.page,
			}))
			t.Cleanup(srv.Close)
			if _, _, body := get(t, srv.URL+DemoPlexAuthPath); body[tt.want] != true {
				t.Errorf("GET %s = %v, want the %s handler", DemoPlexAuthPath, body, tt.want)
			}
		})
	}
}
