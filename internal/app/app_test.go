package app

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func testConfig(t *testing.T, migrate bool) config.Config {
	t.Helper()
	cfg := config.Defaults()
	cfg.Database.Path = filepath.Join(t.TempDir(), "nested", "mithrandir.db")
	cfg.Database.MigrateOnStart = migrate
	cfg.Demo = true
	return cfg
}

// start runs the app on a loopback listener and returns its base URL and a
// function that stops it and returns Run's error.
func start(t *testing.T, cfg config.Config) (string, func() error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serving := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cfg, Options{
			Clock:    func() time.Time { return time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC) },
			NewID:    func() string { return "id" },
			Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
			Listener: ln,
			OnServe:  func() { close(serving) },
		})
	}()
	select {
	case <-serving:
	case err := <-done:
		cancel()
		t.Fatalf("Run returned before serving: %v", err)
	}
	return "http://" + ln.Addr().String(), func() error { cancel(); return <-done }
}

// client opens a fresh connection per request, so shutdown never waits on a
// pooled connection the test left behind.
var client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

func status(t *testing.T, url string) int {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestRunMigratesServesAndShutsDown(t *testing.T) {
	cfg := testConfig(t, true)
	base, stop := start(t, cfg)

	if got := status(t, base+"/healthz"); got != http.StatusOK {
		t.Errorf("GET /healthz = %d, want 200", got)
	}
	if got := status(t, base+"/readyz"); got != http.StatusOK {
		t.Errorf("GET /readyz = %d, want 200 after migrations", got)
	}
	if err := stop(); err != nil {
		t.Fatalf("Run after cancel: %v", err)
	}
	if resp, err := client.Get(base + "/healthz"); err == nil {
		_ = resp.Body.Close()
		t.Error("server still answers after shutdown")
	}

	// The database was migrated and closed cleanly: it reopens at version 1.
	st, err := store.Open(context.Background(), cfg.Database.Path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if v, err := st.SchemaVersion(context.Background()); err != nil || v < 1 {
		t.Errorf("SchemaVersion = %d, %v; want at least 1", v, err)
	}
}

func TestNotReadyWhileMigrationsArePending(t *testing.T) {
	base, stop := start(t, testConfig(t, false))
	defer func() { _ = stop() }()

	if got := status(t, base+"/healthz"); got != http.StatusOK {
		t.Errorf("GET /healthz = %d, want 200", got)
	}
	if got := status(t, base+"/readyz"); got != http.StatusServiceUnavailable {
		t.Errorf("GET /readyz = %d, want 503 with migrate-on-start off and an empty database", got)
	}
}
