package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/telemetry/telemetrytest"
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
	info, stop := startWith(t, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return "http://" + info.Addr, stop
}

// startWith is start with a chosen logger, returning the app's Info.
func startWith(t *testing.T, cfg config.Config, log *slog.Logger) (Info, func() error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	serving := make(chan Info, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cfg, Options{
			Clock:    func() time.Time { return time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC) },
			NewID:    func() string { return "id" },
			Logger:   log,
			Listener: ln,
			OnServe:  func(i Info) { serving <- i },
		})
	}()
	var info Info
	select {
	case info = <-serving:
	case err := <-done:
		cancel()
		t.Fatalf("Run returned before serving: %v", err)
	}
	return info, func() error { cancel(); return <-done }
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
	// Demo mode keeps its deployment key in memory.
	if _, err := os.Stat(filepath.Join(filepath.Dir(cfg.Database.Path), "deployment.key")); !os.IsNotExist(err) {
		t.Errorf("demo mode wrote deployment.key (stat err = %v)", err)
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

	// The clock starts once Run reaches Serve, so a slow startup on a busy
	// CI runner is not mistaken for a runner that never stops.
	serving := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- Run(context.Background(), testConfig(t, true), Options{
			Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
			Listener: ln,
			OnServe:  func(Info) { close(serving) },
		})
	}()
	select {
	case <-serving:
	case err := <-done:
		t.Fatalf("Run returned before serving: %v", err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Error("Run returned nil after Serve failed")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not return after Serve failed; the job runner kept it alive")
	}
}

// Until someone has set Mithrandir up, startup says once how to become the
// admin: sign in with the Plex account that owns the server.
func TestStartupSaysHowToBecomeAdminUntilAUserExists(t *testing.T) {
	cfg := testConfig(t, true)
	cfg.Server.PublicURL = "https://mithrandir.example.com"
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))

	info, stop := startWith(t, cfg, log)
	if !info.Unclaimed {
		t.Error("Unclaimed = false on a new instance")
	}
	if n := strings.Count(logs.String(), "sign in with the Plex account that owns your Plex server"); n != 1 ||
		!strings.Contains(logs.String(), "url=https://mithrandir.example.com") {
		t.Errorf("how to become the admin logged %d times, want once with the public URL:\n%s", n, logs.String())
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(context.Background(), cfg.Database.Path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(context.Background(), store.NewUser{PlexUUID: "plex-a", Role: store.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	logs.Reset()
	info, stop = startWith(t, cfg, log)
	defer func() { _ = stop() }()
	if info.Unclaimed || strings.Contains(logs.String(), "become the admin") {
		t.Errorf("Unclaimed = %v with a user, logs:\n%s", info.Unclaimed, logs.String())
	}
}

// Without a public URL Mithrandir cannot know the address people reach it
// at, so it says to open it at its IP address.
func TestStartupSaysToOpenTheIPAddressWithoutPublicURL(t *testing.T) {
	cfg := testConfig(t, true)
	var logs bytes.Buffer
	_, stop := startWith(t, cfg, slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { _ = stop() })
	if !strings.Contains(logs.String(), "open Mithrandir at its IP address") {
		t.Errorf("startup does not say to open Mithrandir at its IP address:\n%s", logs.String())
	}
}

// postJSON posts body from the configured public origin and returns the
// status and the cookies the response set.
func postJSON(t *testing.T, url string, body any, cookies ...*http.Cookie) (int, []*http.Cookie) {
	t.Helper()
	b, _ := json.Marshal(body)
	return post(t, url, "application/json", b, nil, cookies...)
}

// post sends a same-origin POST and decodes a JSON answer into out, if set.
func post(t *testing.T, url, contentType string, body []byte, out any, cookies ...*http.Cookie) (int, []*http.Cookie) {
	t.Helper()
	r, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", contentType)
	r.Header.Set("Origin", "https://mithrandir.example.com")
	for _, c := range cookies {
		r.AddCookie(c)
	}
	resp, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("decode %s: %v", url, err)
		}
	}
	return resp.StatusCode, resp.Cookies()
}

// A hosted demo's logs are out of reach, so nothing is needed from them:
// the demo owner owns the fake Plex server, so their login makes them the
// first admin, even at a public name.
func TestDemoOwnerSignsInAsTheFirstAdmin(t *testing.T) {
	cfg := testConfig(t, true)
	cfg.Server.PublicURL = "https://mithrandir.example.com"
	info, stop := startWith(t, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = stop() })
	demoSignIn(t, "http://"+info.Addr, map[string]string{"kind": "login"})
}

// demoSignIn starts a sign-in with body, approves it on the demo's fake
// Plex page as the demo owner, and checks the poll starts a session.
func demoSignIn(t *testing.T, base string, body map[string]string) {
	t.Helper()
	var started struct {
		AuthURL string `json:"authUrl"`
	}
	b, _ := json.Marshal(body)
	code, cookies := post(t, base+"/api/v1/auth/plex/start", "application/json", b, &started)
	if code != http.StatusCreated || len(cookies) != 1 {
		t.Fatalf("start = %d with cookies %v, want 201 and the sign-in cookie", code, cookies)
	}
	// The person approves the PIN on the demo's fake Plex page, served by
	// the app itself, as the demo owner.
	page, fragment, _ := strings.Cut(started.AuthURL, "#?")
	q, _ := url.ParseQuery(fragment)
	if page != "/demo/plex/auth" || q.Get("code") == "" {
		t.Fatalf("authUrl = %q, want the demo sign-in page with a code", started.AuthURL)
	}
	form := url.Values{"code": {q.Get("code")}, "account": {"fake-user-0001"}}
	if code, _ := post(t, base+page, "application/x-www-form-urlencoded", []byte(form.Encode()), nil); code != http.StatusOK {
		t.Fatalf("approve on the demo sign-in page = %d, want 200", code)
	}
	code, cookies = postJSON(t, base+"/api/v1/auth/plex/poll", struct{}{}, cookies[0])
	if code != http.StatusOK {
		t.Fatalf("poll = %d, want 200", code)
	}
	var session bool
	for _, c := range cookies {
		session = session || (c.Name == "__Host-mithrandir_session" && c.Value != "")
	}
	if !session {
		t.Errorf("poll set cookies %v, want a session", cookies)
	}
}

func TestDemoModeSeedsTheFakeModelForEveryRole(t *testing.T) {
	cfg := testConfig(t, true)
	info, stop := startWith(t, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.Database.Path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-admin", Username: "admin", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	providers, err := a.AIProviders(ctx)
	if err != nil || len(providers) != 1 || providers[0].BaseURL != info.ModelURL+"/v1" || providers[0].APIKeySealed != nil {
		t.Fatalf("AIProviders = %+v, %v; want one keyless provider at the fake model server", providers, err)
	}
	roles, err := a.AIRoleModels(ctx)
	if err != nil || len(roles) != 3 {
		t.Fatalf("AIRoleModels = %+v, %v; want all three roles", roles, err)
	}
	for _, r := range roles {
		if r.ProviderID != providers[0].ID {
			t.Errorf("role %s uses provider %s, want %s", r.Role, r.ProviderID, providers[0].ID)
		}
	}
}

// builtinModelDir is where `make model` (which `make test` runs first) puts
// the builtin embedding model's files.
const builtinModelDir = "../../models/granite-embedding-small-english-r2"

// realConfig is testConfig for the real setup rather than demo mode, with
// the builtin model's files in dir.
func realConfig(t *testing.T, dir string) config.Config {
	t.Helper()
	cfg := testConfig(t, true)
	cfg.Demo = false
	cfg.DeploymentKey = config.Secret(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	cfg.Models.BuiltinDir = dir
	return cfg
}

// runOnce starts the app with cfg, stops it, and opens its database as an
// admin.
func runOnce(t *testing.T, cfg config.Config) (*store.Store, *store.Admin) {
	t.Helper()
	if err := func() error { _, stop := start(t, cfg); return stop() }(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.Database.Path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	u, err := st.UserByPlexUUID(ctx, "plex-admin")
	if errors.Is(err, store.ErrNotFound) {
		u, err = st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-admin", Username: "admin", Role: store.RoleAdmin})
	}
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return st, a
}

func TestStartupPicksTheBuiltinEmbedderForEmbed(t *testing.T) {
	ctx := context.Background()
	st, a := runOnce(t, realConfig(t, builtinModelDir))
	providers, err := a.AIProviders(ctx)
	if err != nil || len(providers) != 1 || providers[0].Type != "builtin" || providers[0].Name != "Built-in (Granite small r2)" {
		t.Fatalf("AIProviders = %+v, %v; want the builtin provider", providers, err)
	}
	roles, err := a.AIRoleModels(ctx)
	if err != nil || len(roles) != 1 || roles[0].Role != "embed" || roles[0].ProviderID != providers[0].ID || roles[0].Model != "granite-embedding-small-english-r2" {
		t.Fatalf("AIRoleModels = %+v, %v; want only Embed, on the builtin model", roles, err)
	}
	// So the first sync queues index.library.
	if on, err := index.Enabled(ctx, st); err != nil || !on {
		t.Errorf("index.Enabled = %v, %v; want true", on, err)
	}
}

func TestStartupLeavesEmbedUnpickedWithoutTheBuiltinModel(t *testing.T) {
	ctx := context.Background()
	_, a := runOnce(t, realConfig(t, t.TempDir()))
	providers, err := a.AIProviders(ctx)
	if err != nil || len(providers) != 0 {
		t.Fatalf("AIProviders = %+v, %v; want none", providers, err)
	}
	roles, err := a.AIRoleModels(ctx)
	if err != nil || len(roles) != 0 {
		t.Fatalf("AIRoleModels = %+v, %v; want none", roles, err)
	}
}

func TestStartupNeverChangesAnEmbedPick(t *testing.T) {
	ctx := context.Background()
	cfg := realConfig(t, t.TempDir())
	st, a := runOnce(t, cfg)
	if _, err := a.CreateAIProvider(ctx, store.AIProvider{ID: "ollama", Type: "ollama", Name: "Ollama", BaseURL: "http://ollama:11434"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAIRoleModel(ctx, store.AIRoleModel{Role: "embed", ProviderID: "ollama", Model: "embeddinggemma"}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	cfg.Models.BuiltinDir = builtinModelDir
	_, a = runOnce(t, cfg)
	providers, err := a.AIProviders(ctx)
	if err != nil || len(providers) != 1 || providers[0].ID != "ollama" {
		t.Fatalf("AIProviders = %+v, %v; want only Ollama", providers, err)
	}
	roles, err := a.AIRoleModels(ctx)
	if err != nil || len(roles) != 1 || roles[0].ProviderID != "ollama" || roles[0].Model != "embeddinggemma" {
		t.Fatalf("AIRoleModels = %+v, %v; want Embed still on Ollama", roles, err)
	}
}

func TestStalePruningAtStartupAndOnEachTick(t *testing.T) {
	cfg := testConfig(t, true)
	ctx := context.Background()
	now := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	st, err := store.Open(ctx, cfg.Database.Path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	stale := func(name string) []byte {
		t.Helper()
		h := sha256.Sum256([]byte(name))
		if _, err := st.CreateSetupInvitation(ctx, h[:], now.Add(-2*store.StaleAuthAge)); err != nil {
			t.Fatal(err)
		}
		return h[:]
	}
	gone := func(h []byte) bool {
		t.Helper()
		_, err := st.InvitationByCapabilityHash(ctx, h)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			t.Fatal(err)
		}
		return errors.Is(err, store.ErrNotFound)
	}
	before := stale("before startup")
	oldUsage := usageAt(t, cfg.Database.Path, now.Add(-(store.DefaultUsageRetentionDays+1)*24*time.Hour))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	ticks := make(chan time.Time)
	serving, done := make(chan Info, 1), make(chan error, 1)
	go func() {
		done <- Run(runCtx, cfg, Options{
			Clock: func() time.Time { return now }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			Listener: ln, OnServe: func(i Info) { serving <- i }, PruneTicks: ticks,
		})
	}()
	select {
	case <-serving:
	case err := <-done:
		cancel()
		t.Fatalf("Run returned before serving: %v", err)
	}
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	if !gone(before) {
		t.Error("an invitation that expired two days before startup is still there")
	}
	if b, err := st.AITokenBudget(ctx, oldUsage, time.Time{}); err != nil || b.Used != 0 {
		t.Errorf("a model call older than the usage retention left %d tokens (%v), want it deleted at startup", b.Used, err)
	}

	later := stale("after startup")
	// The loop takes one tick at a time, so once it takes the second, the
	// prune for the first has finished.
	ticks <- now
	ticks <- now
	if !gone(later) {
		t.Error("an invitation that expired two days ago is still there after a tick")
	}
}

func TestServerTimeouts(t *testing.T) {
	srv := serverFor(http.NotFoundHandler())
	if srv.ReadTimeout != 0 || srv.WriteTimeout != 0 {
		t.Errorf("ReadTimeout %v, WriteTimeout %v, want none: they would cut off the event stream", srv.ReadTimeout, srv.WriteTimeout)
	}
	if srv.ReadHeaderTimeout <= 0 || srv.IdleTimeout <= 0 || srv.MaxHeaderBytes <= 0 || srv.MaxHeaderBytes >= http.DefaultMaxHeaderBytes {
		t.Errorf("ReadHeaderTimeout %v, IdleTimeout %v, MaxHeaderBytes %d, want all set, headers under the 1 MB default",
			srv.ReadHeaderTimeout, srv.IdleTimeout, srv.MaxHeaderBytes)
	}
}

// usageAt records a model call of 100 tokens made at when in the database
// at path, and returns its provider's ID.
func usageAt(t *testing.T, path string, when time.Time) string {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, path, store.Options{Clock: func() time.Time { return when }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-usage", Username: "usage", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.CreateAIProvider(ctx, store.AIProvider{ID: "claude", Type: "anthropic", Name: "Claude"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RecordAIUsage(ctx, store.AIUsage{ProviderID: p.ID, Role: "chat", Model: "sonnet", InputTokens: 100, OK: true}); err != nil {
		t.Fatal(err)
	}
	if b, err := st.AITokenBudget(ctx, p.ID, time.Time{}); err != nil || b.Used != 100 {
		t.Fatalf("recorded %d tokens (%v), want 100", b.Used, err)
	}
	return p.ID
}

// enableMetrics turns /metrics on in the database at path, as an admin
// does in Settings > Monitoring.
func enableMetrics(t *testing.T, path string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-admin", Username: "admin", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetMetricsEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
}

func TestDemoModeServesMetricsOnlyWhenEnabled(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		cfg := testConfig(t, true)
		if enabled {
			enableMetrics(t, cfg.Database.Path)
		}
		base, stop := start(t, cfg)
		want := http.StatusNotFound
		if enabled {
			want = http.StatusOK
		}
		if got := status(t, base+"/healthz"); got != http.StatusOK {
			t.Errorf("GET /healthz = %d, want 200", got)
		}
		resp, err := client.Get(base + "/metrics")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("metrics enabled=%v: GET /metrics = %d, want %d", enabled, resp.StatusCode, want)
		}
		if enabled {
			for _, series := range []string{`mithrandir_build_info{version="dev"} 1`, `mithrandir_http_requests_total{code="200",method="GET",route="/healthz"} 1`, `mithrandir_index_items{state="ready"} 0`} {
				if !strings.Contains(string(body), series) {
					t.Errorf("scrape has no %s", series)
				}
			}
		}
		if err := stop(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOTLPExportSeesARequestAJobAndALog(t *testing.T) {
	recv := telemetrytest.Start(t)
	cfg := testConfig(t, true)
	cfg.OTel.ExporterOTLPEndpoint = recv.URL
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.Database.Path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnqueueInstanceJob(ctx, "test.unhandled", nil); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	jobDone := make(chan struct{})
	log := slog.New(onMessage{"no handler for job type", jobDone})
	info, stop := startWith(t, cfg, log)
	base := "http://" + info.Addr
	if got := status(t, base+"/healthz"); got != http.StatusOK {
		t.Errorf("GET /healthz = %d, want 200", got)
	}
	if got := status(t, base+"/metrics"); got != http.StatusNotFound {
		t.Errorf("GET /metrics = %d, want 404 while metrics are off in Settings", got)
	}
	select {
	case <-jobDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the queued job never ran")
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, s := range recv.Spans() {
		names = append(names, s.Name)
	}
	for _, want := range []string{"GET /healthz", "job test.unhandled"} {
		if !slices.Contains(names, want) {
			t.Errorf("spans = %v, want %q", names, want)
		}
	}
	if !slices.Contains(recv.Logs(), "serving") {
		t.Errorf("logs = %v, want the serving record", recv.Logs())
	}
	if !slices.Contains(recv.Metrics(), "mithrandir_http_requests_total") {
		t.Errorf("metrics = %v, want mithrandir_http_requests_total", recv.Metrics())
	}
}

// onMessage is a log handler that closes done on the first record with msg.
type onMessage struct {
	msg  string
	done chan struct{}
}

func (h onMessage) Enabled(context.Context, slog.Level) bool { return true }
func (h onMessage) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h onMessage) WithGroup(string) slog.Handler            { return h }

func (h onMessage) Handle(_ context.Context, r slog.Record) error {
	if r.Message == h.msg {
		select {
		case <-h.done:
		default:
			close(h.done)
		}
	}
	return nil
}

// Each kind of work has its own queue, so none waits behind another, and
// every change to a collection or playlist shares one, so they keep their
// order. A job type renamed onto another queue fails here.
func TestEachKindOfJobHasItsQueue(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		catalog.SyncJobType:       "plex",
		index.JobType:             "index",
		categorize.JobType:        "proposals",
		categorize.SummaryJobType: "summary",
		chat.JobType:              "chat",
		outputs.ApplyJobType:      "output",
		outputs.ReconcileJobType:  "output",
		outputs.UpdateJobType:     "output",
		outputs.DeleteJobType:     "output",
		outputs.ResyncJobType:     "output",
		outputs.PullJobType:       "output",
		outputs.NewMediaJobType:   "outputs",
	}
	queues := map[string]bool{}
	for jobType, queue := range want {
		if got := store.JobQueue(jobType); got != queue {
			t.Errorf("%s waits on %q, want %q", jobType, got, queue)
		}
		queues[queue] = true
	}
	if len(queues) != 7 {
		t.Errorf("%d queues, want 7", len(queues))
	}
}
