package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// testKey is deliberately low-entropy so secret scanners never mistake it.
var testKey = strings.Repeat("t", 40)

type entry struct {
	name, body string
	kind       byte
}

func bundle(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.kind, Mode: 0o644, Size: int64(len(e.body))}
		if e.kind == tar.TypeSymlink {
			h.Linkname, h.Size = "/etc/passwd", 0
		}
		if e.kind == tar.TypeDir {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err := io.WriteString(tw, e.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// newServer returns a service whose suite prints the uploaded Makefile, its
// environment and the suite name, and exits 3 for the suite "model".
func newServer(t *testing.T) *server {
	t.Helper()
	return &server{
		key: testKey, suites: allSuites(), workDir: t.TempDir(), maxUpload: maxBundle,
		env:   childEnv([]string{"HARNESS_KEY=" + testKey, "PLEX_TEST_OWNER_TOKEN=tok"}),
		ticks: func() (<-chan time.Time, func()) { return nil, func() {} },
		run: func(_ context.Context, dir, suite string, env []string, out io.Writer) int {
			b, _ := os.ReadFile(filepath.Join(dir, "Makefile"))
			_, _ = io.WriteString(out, string(b)+"|"+strings.Join(env, ",")+"|"+suite+"\n")
			if suite == "model" {
				return 3
			}
			return 0
		},
	}
}

func post(t *testing.T, h http.Handler, key, suite string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/runs?suite="+url.QueryEscape(suite), bytes.NewReader(body))
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestARunStreamsTheSuiteAndItsExitCode(t *testing.T) {
	s := newServer(t)
	b := bundle(t, entry{name: "Makefile", body: "all:", kind: tar.TypeReg})
	for suite, want := range map[string]string{
		"plex":  "all:|PLEX_TEST_OWNER_TOKEN=tok|plex\nharness: exit 0\n",
		"model": "all:|PLEX_TEST_OWNER_TOKEN=tok|model\nharness: exit 3\n",
	} {
		w := post(t, s.routes(), testKey, suite, b)
		if w.Code != http.StatusOK || w.Body.String() != want {
			t.Errorf("%s: %d %q, want 200 %q", suite, w.Code, w.Body.String(), want)
		}
	}
	if left, _ := os.ReadDir(s.workDir); len(left) != 0 {
		t.Errorf("run directories left behind: %v", left)
	}
}

// A suite that prints nothing for a while still sends a line on every tick
// of silence, so Railway's edge does not close the stream.
func TestASilentRunSaysItIsStillRunning(t *testing.T) {
	s := newServer(t)
	ticks := make(chan time.Time)
	s.ticks = func() (<-chan time.Time, func()) { return ticks, func() {} }
	s.run = func(_ context.Context, _, _ string, _ []string, out io.Writer) int {
		_, _ = io.WriteString(out, "a\n")
		ticks <- time.Time{} // the log spoke since the last tick: nothing
		ticks <- time.Time{} // silent: a heartbeat
		ticks <- time.Time{} // still silent: another
		return 0
	}
	w := post(t, s.routes(), testKey, "plex", bundle(t, entry{name: "Makefile", body: "all:", kind: tar.TypeReg}))
	want := "a\nharness: still running\nharness: still running\nharness: exit 0\n"
	if got := w.Body.String(); got != want {
		t.Errorf("log = %q, want %q", got, want)
	}
}

func TestRunsNeedTheKeyAndAKnownSuite(t *testing.T) {
	s := newServer(t)
	b := bundle(t, entry{name: "Makefile", body: "all:", kind: tar.TypeReg})
	for name, tc := range map[string]struct {
		key, suite string
		want       int
	}{
		"no key":        {"", "plex", http.StatusUnauthorized},
		"wrong key":     {"k-wrong", "plex", http.StatusUnauthorized},
		"unknown suite": {testKey, "rm -rf", http.StatusBadRequest},
	} {
		if w := post(t, s.routes(), tc.key, tc.suite, b); w.Code != tc.want {
			t.Errorf("%s: %d, want %d", name, w.Code, tc.want)
		}
	}
}

func TestOneRunAtATime(t *testing.T) {
	s := newServer(t)
	s.busy.Lock()
	defer s.busy.Unlock()
	if w := post(t, s.routes(), testKey, "plex", bundle(t)); w.Code != http.StatusConflict {
		t.Errorf("second run = %d, want 409", w.Code)
	}
}

func TestBundlesStayInsideTheRunDirectory(t *testing.T) {
	for name, e := range map[string]entry{
		"parent path":   {name: "../escape", body: "x", kind: tar.TypeReg},
		"absolute path": {name: "/tmp/escape", body: "x", kind: tar.TypeReg},
		"symlink":       {name: "link", kind: tar.TypeSymlink},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			w := post(t, s.routes(), testKey, "plex", bundle(t, e))
			if w.Code != http.StatusBadRequest {
				t.Errorf("%d %q, want 400", w.Code, w.Body.String())
			}
		})
	}
}

func TestUnpackKeepsDirectoriesAndFiles(t *testing.T) {
	dir := t.TempDir()
	b := bundle(t, entry{name: "internal/", kind: tar.TypeDir}, entry{name: "internal/x/a.go", body: "package x", kind: tar.TypeReg})
	if err := unpack(bytes.NewReader(b), dir, bundleLimits); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "internal", "x", "a.go")); err != nil || string(got) != "package x" {
		t.Errorf("a.go = %q, %v", got, err)
	}
}

func TestUnpackRefusesBundlesPastItsLimits(t *testing.T) {
	file := func(name string, size int) entry {
		return entry{name: name, body: strings.Repeat("x", size), kind: tar.TypeReg}
	}
	lim := limits{entries: 3, bytes: 100}
	for name, tc := range map[string]struct {
		entries []entry
		wantErr bool
	}{
		"at both limits":         {[]entry{file("a", 50), file("b", 30), file("c", 20)}, false},
		"one entry too many":     {[]entry{file("a", 1), file("b", 1), file("c", 1), file("d", 1)}, true},
		"one file too big":       {[]entry{file("a", 101)}, true},
		"files add up too large": {[]entry{file("a", 60), file("b", 41)}, true},
	} {
		t.Run(name, func(t *testing.T) {
			err := unpack(bytes.NewReader(bundle(t, tc.entries...)), t.TempDir(), lim)
			if (err != nil) != tc.wantErr {
				t.Errorf("unpack = %v, want error %v", err, tc.wantErr)
			}
		})
	}
}

func TestUploadsPastTheCompressedLimitAreRefused(t *testing.T) {
	s := newServer(t)
	s.maxUpload = 1 << 10
	// Random bytes do not compress, so the bundle is bigger than the cap.
	noise := make([]byte, 4<<10)
	rng := rand.New(rand.NewChaCha8([32]byte{}))
	for i := range noise {
		noise[i] = byte(rng.Uint32())
	}
	b := bundle(t, entry{name: "noise", body: string(noise), kind: tar.TypeReg})
	if w := post(t, s.routes(), testKey, "plex", b); w.Code != http.StatusBadRequest {
		t.Errorf("oversized upload = %d %q, want 400", w.Code, w.Body.String())
	}
	s.maxUpload = maxBundle
	if w := post(t, s.routes(), testKey, "plex", b); w.Code != http.StatusOK {
		t.Errorf("the same upload under the real cap = %d, want 200", w.Code)
	}
}

func TestCancellingARunKillsEverythingItStarted(t *testing.T) {
	dir := t.TempDir()
	// The suite starts a grandchild that would outlive make on its own.
	mk := "harness-suite:\n\tsh -c 'sleep 30 & echo $$! > pid; wait'\n"
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mk), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int)
	go func() { done <- runMake(ctx, dir, "plex", os.Environ(), io.Discard) }()
	// Polls are bounded by a deadline, never by sleeping: a missing make or a
	// slow kernel fails the test instead of hanging it.
	deadline := time.Now().Add(30 * time.Second)
	var pid int
	for pid == 0 {
		select {
		case code := <-done:
			t.Fatalf("the run exited %d before its suite started", code)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the suite never wrote its pid")
		}
		b, _ := os.ReadFile(filepath.Join(dir, "pid"))
		_, _ = fmt.Sscan(string(b), &pid)
		runtime.Gosched()
	}
	cancel()
	if code := <-done; code == 0 {
		t.Error("a cancelled run exited 0")
	}
	// Killed and orphaned, it is gone or a zombie waiting for init to reap
	// it; give the kernel a moment to deliver the signal.
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !running(pid) {
			return
		}
		runtime.Gosched()
	}
	t.Errorf("sleep (pid %d) outlived the cancelled run", pid)
}

// running reports whether pid is alive and not a zombie (Linux).
func running(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	// The state follows the command name, which is in parentheses.
	i := bytes.LastIndexByte(b, ')')
	return i < 0 || i+2 >= len(b) || b[i+2] != 'Z'
}
