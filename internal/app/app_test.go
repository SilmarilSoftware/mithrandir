package app

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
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
			OnServe:  func(Info) { close(serving) },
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

func TestDemoModeStartsTheFakesAndIsReady(t *testing.T) {
	t.Chdir(t.TempDir()) // the default database path must not be created
	cfg := config.Defaults()
	cfg.Demo = true

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serving := make(chan Info, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cfg, Options{
			Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
			Listener: ln,
			OnServe:  func(info Info) { serving <- info },
		})
	}()
	var info Info
	select {
	case info = <-serving:
	case err := <-done:
		cancel()
		t.Fatalf("Run returned before serving: %v", err)
	}

	base := "http://" + ln.Addr().String()
	if got := status(t, base+"/readyz"); got != http.StatusOK {
		t.Errorf("GET /readyz in demo mode = %d, want 200", got)
	}
	if info.PlexURL == "" || info.ModelURL == "" {
		t.Fatalf("Info = %+v, want the fake URLs", info)
	}
	if got := status(t, info.PlexURL+"/identity"); got != http.StatusOK {
		t.Errorf("fake Plex /identity = %d", got)
	}
	if got := status(t, info.ModelURL+"/v1/models"); got != http.StatusOK {
		t.Errorf("fake model server /v1/models = %d", got)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, err := os.Stat(cfg.Database.Path); !os.IsNotExist(err) {
		t.Errorf("demo mode created %s; want a temporary database", cfg.Database.Path)
	}
}

func TestSignedInRoutesNeedASession(t *testing.T) {
	cfg := testConfig(t, true)
	cfg.DeploymentKey = config.Secret(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	base, stop := start(t, cfg)
	if got := status(t, base+"/api/v1/auth/session"); got != http.StatusUnauthorized {
		t.Errorf("GET /api/v1/auth/session signed out = %d, want 401", got)
	}
	if err := stop(); err != nil {
		t.Errorf("Run = %v", err)
	}
}

func TestStartupRecoversInterruptedJobs(t *testing.T) {
	cfg := testConfig(t, true)
	ctx := context.Background()

	// A previous process took a job and died before finishing it.
	st, err := store.Open(ctx, cfg.Database.Path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	queued, err := st.EnqueueInstanceJob(ctx, "test.interrupted", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := st.ReceiveJob(ctx); err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	_, stop := start(t, cfg)
	if err := stop(); err != nil {
		t.Fatalf("Run after cancel: %v", err)
	}

	st, err = store.Open(ctx, cfg.Database.Path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	// Recovery runs before the app serves, so the run is no longer marked
	// running. No handler is registered for its type, so the runner may also
	// have failed it already.
	got, err := st.JobRunByID(ctx, queued.ID)
	if err != nil || got.Status == store.JobRunning || got.Error == "" {
		t.Errorf("job after startup = %+v, %v; want recovered", got, err)
	}
}

func TestRunReturnsWhenServingFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close() // Serve fails at once on a closed listener.

	done := make(chan error, 1)
	go func() {
		done <- Run(context.Background(), testConfig(t, true), Options{
			Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
			Listener: ln,
		})
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("Run returned nil after Serve failed")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not return after Serve failed; the job runner kept it alive")
	}
}
