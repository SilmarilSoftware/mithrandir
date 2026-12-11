// Command mithrandirtest is the Railway test harness's run service. CI or a
// laptop (`make harness SUITE=plex`) uploads a gzipped tarball of the
// working tree; the service unpacks it in a fresh directory, runs that
// suite's `make harness-suite` next to the private test servers, and streams
// the log back. The last line is `harness: exit <code>`.
//
// The key is the only trust check: whoever holds it runs code here with the
// test accounts' tokens, which own nothing but the test servers. It runs one
// suite at a time, because the suites share one Plex server.
package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	maxBundle  = 512 << 20 // bytes of compressed upload
	runTimeout = 90 * time.Minute
)

// limits bound what one bundle may unpack to, so a bad or hostile upload
// cannot fill the service's disk.
type limits struct {
	entries int
	bytes   int64 // uncompressed
}

var bundleLimits = limits{entries: 50_000, bytes: 4 << 30}

type server struct {
	key string
	// suites are the names a caller may ask for. Each runs
	// `make harness-suite SUITE=<name>` from the uploaded tree.
	suites  map[string]bool
	workDir string
	// maxUpload caps the compressed upload in bytes.
	maxUpload int64
	env       []string
	// run runs the suite in dir and returns its exit code. Tests replace it.
	run func(ctx context.Context, dir, suite string, env []string, out io.Writer) int
	// ticks starts the clock that checks the log for silence, and returns
	// it with a function that stops it. Tests replace it.
	ticks func() (<-chan time.Time, func())
	busy  sync.Mutex
}

// heartbeatEvery is how long a run may print nothing before the service
// says it is still running. Railway's edge closes a response that sends
// nothing for 5 minutes, and a small model's first reply on a CPU can take
// longer than that.
const heartbeatEvery = time.Minute

func everyMinute() (<-chan time.Time, func()) {
	t := time.NewTicker(heartbeatEvery)
	return t.C, t.Stop
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	key := os.Getenv("HARNESS_KEY")
	if len(key) < 32 {
		log.Error("HARNESS_KEY must be set to at least 32 characters")
		os.Exit(1)
	}
	s := &server{key: key, suites: allSuites(), workDir: os.TempDir(), maxUpload: maxBundle, env: childEnv(os.Environ()), run: runMake, ticks: everyMinute}
	addr := ":" + envOr("PORT", "8080")
	srv := &http.Server{Addr: addr, Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second}
	log.Info("mithrandirtest listening", "addr", addr)
	if err := srv.ListenAndServe(); err != nil {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}

func allSuites() map[string]bool {
	return map[string]bool{"plex": true, "plex-journey": true, "model": true, "perf": true, "providers": true}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// childEnv is the service's environment without its own key, so a suite can
// never read or print it.
func childEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "HARNESS_KEY=") {
			out = append(out, kv)
		}
	}
	return out
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok\n") })
	mux.HandleFunc("POST /runs", s.handleRun)
	return mux
}

func (s *server) authorized(r *http.Request) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && subtle.ConstantTimeCompare([]byte(got), []byte(s.key)) == 1
}

func (s *server) handleRun(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	suite := r.URL.Query().Get("suite")
	if !s.suites[suite] {
		http.Error(w, fmt.Sprintf("unknown suite %q", suite), http.StatusBadRequest)
		return
	}
	if !s.busy.TryLock() {
		http.Error(w, "another suite is running; try again when it ends", http.StatusConflict)
		return
	}
	defer s.busy.Unlock()

	dir, err := os.MkdirTemp(s.workDir, "run-")
	if err != nil {
		http.Error(w, "no work directory", http.StatusInternalServerError)
		return
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := unpack(http.MaxBytesReader(w, r.Body, s.maxUpload), dir, bundleLimits); err != nil {
		http.Error(w, "bad bundle: "+err.Error(), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	out := &flushWriter{w: w}
	ctx, cancel := context.WithTimeout(r.Context(), runTimeout)
	defer cancel()
	stop := out.heartbeat(s.ticks)
	code := s.run(ctx, dir, suite, s.env, out)
	stop()
	_, _ = fmt.Fprintf(out, "harness: exit %d\n", code)
}

// flushWriter sends each write to the caller at once, so the log streams.
type flushWriter struct {
	mu    sync.Mutex
	w     http.ResponseWriter
	wrote bool // since the last tick
}

func (f *flushWriter) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wrote = true
	return f.write(p)
}

func (f *flushWriter) write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	if fl, ok := f.w.(http.Flusher); ok {
		fl.Flush()
	}
	return n, err
}

// heartbeat prints a line on each tick that finds the log silent since the
// one before, so the connection never goes quiet long enough to be closed.
// The returned function stops it and waits until it has.
func (f *flushWriter) heartbeat(ticks func() (<-chan time.Time, func())) func() {
	c, stopTicks := ticks()
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-quit:
				return
			case <-c:
				f.mu.Lock()
				if !f.wrote {
					_, _ = f.write([]byte("harness: still running\n"))
				}
				f.wrote = false
				f.mu.Unlock()
			}
		}
	}()
	return func() { stopTicks(); close(quit); <-done }
}

func runMake(ctx context.Context, dir, suite string, env []string, out io.Writer) int {
	cmd := exec.CommandContext(ctx, "make", "harness-suite", "SUITE="+suite) //nolint:gosec // G204: suite is one of the fixed names in s.suites
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, out, out
	// make and everything it starts (go test, test binaries) share one
	// process group, and a timeout or a caller who hangs up kills all of it,
	// so nothing keeps using the shared Plex server after the run ends.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit) && exit.ExitCode() > 0:
		return exit.ExitCode()
	default:
		_, _ = fmt.Fprintf(out, "harness: %v\n", err)
		return 1
	}
}

// unpack writes a gzipped tarball of regular files and directories into dir.
// It refuses links, devices, any path that leaves dir, and bundles past lim.
func unpack(r io.Reader, dir string, lim limits) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	budget := lim.bytes
	for n := 0; ; n++ {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if n >= lim.entries {
			return fmt.Errorf("more than %d entries", lim.entries)
		}
		if !filepath.IsLocal(h.Name) {
			return fmt.Errorf("path %q leaves the bundle", h.Name)
		}
		target := filepath.Join(dir, h.Name) //nolint:gosec // G305: filepath.IsLocal above refuses any name that leaves dir
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			if h.Size < 0 || h.Size > lim.bytes {
				return fmt.Errorf("unpacks to more than %d bytes", budget)
			}
			lim.bytes -= h.Size
			if err := writeFile(target, tr, h.Size, h.FileInfo().Mode().Perm()&0o755); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%q is not a file or directory", h.Name)
		}
	}
}

func writeFile(path string, r io.Reader, size int64, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode|0o600) //nolint:gosec // G304: path is checked local to the run directory
	if err != nil {
		return err
	}
	if _, err := io.CopyN(f, r, size); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
