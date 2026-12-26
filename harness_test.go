package mithrandir_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// The harness's speed check (check_model_speed in scripts/harness-suite.sh)
// decides whether the plex-journey runs at all, and a real run only ever
// shows whichever speed Railway's host has that night. So this runs the
// function from the script against a fake Ollama with sleep stubbed, through
// each of its paths.

// fakeOllama answers /api/generate with one scripted speed a call, in tokens
// a second; the last repeats, and a negative one answers 500. It keeps the
// probes it was sent.
type fakeOllama struct {
	mu     sync.Mutex
	rates  []float64
	probes []map[string]any
}

func (f *fakeOllama) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var probe map[string]any
	if r.Method != http.MethodPost || r.URL.Path != "/api/generate" || json.NewDecoder(r.Body).Decode(&probe) != nil {
		http.Error(w, "unexpected request", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	rate := f.rates[min(len(f.probes), len(f.rates)-1)]
	f.probes = append(f.probes, probe)
	f.mu.Unlock()
	if rate < 0 {
		http.Error(w, "model runner stopped", http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"eval_count":    64,
		"eval_duration": int64(64 / rate * 1e9),
	})
}

// harnessFunctions returns the named functions of scripts/harness-suite.sh.
func harnessFunctions(t *testing.T, names ...string) string {
	t.Helper()
	script, out := readText(t, "scripts/harness-suite.sh"), ""
	for _, name := range names {
		fn := regexp.MustCompile(`(?ms)^` + name + `\(\) \{(?: [^\n]*\}|\n.*?^\})\n`).FindString(script)
		if fn == "" {
			t.Fatalf("scripts/harness-suite.sh has no %s function", name)
		}
		out += fn
	}
	return out
}

// When the journey fails, only a host measured as too slow has it run again.
func TestHarnessBlamesOnlyASlowHostForAFailedJourney(t *testing.T) {
	fn := harnessFunctions(t, "model_speed", "check_slow_failure")
	for name, tt := range map[string]struct {
		rate     float64
		notReady bool
	}{
		"a fast host":              {8, false},
		"a slow host":              {4.2, true},
		"an Ollama with no answer": {-1, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ollama := &fakeOllama{rates: []float64{tt.rate}}
			srv := httptest.NewServer(ollama)
			defer srv.Close()
			cmd := exec.Command("bash", "-c", "set -euo pipefail\n"+fn+"chat=harness/qwen3-1.7b\ncheck_slow_failure\n")
			cmd.Env = append(os.Environ(), "OLLAMA_URL="+srv.URL, "OLLAMA_MIN_TOKENS_PER_SEC=",
				"NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := strings.Contains(string(out), "harness: not ready: Railway's host is too slow::The journey failed"); got != tt.notReady {
				t.Errorf("not ready = %v, want %v\n%s", got, tt.notReady, out)
			}
			if len(ollama.probes) != 1 {
				t.Errorf("Ollama got %d probes, want 1", len(ollama.probes))
			}
		})
	}
}

// Railway can put Ollama to sleep just as a suite starts. On 2026-12-25 it
// answered the first request and dropped the second (#694). Preparing the
// models must ride that out, and still fail when Ollama stays broken.
func TestHarnessPreparesModelsThroughARestart(t *testing.T) {
	fn := harnessFunctions(t, "harness_name", "ollama_setup", "prepare_models")
	for name, tt := range map[string]struct {
		drops int32 // how many requests in a row lose their connection
		fails bool
	}{
		"awake":         {0, false},
		"restarting":    {3, false},
		"stays offline": {1000, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var requests, dropped atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/version" {
					return
				}
				if dropped.Load() < tt.drops {
					dropped.Add(1)
					panic(http.ErrAbortHandler)
				}
				requests.Add(1)
				_, _ = io.WriteString(w, `{"status":"success"}`)
			}))
			defer srv.Close()
			cmd := exec.Command("bash", "-c", "set -euo pipefail\nsleep() { :; }\n"+fn+"prepare_models\necho \"ready: $chat $embedders\"\n")
			cmd.Env = append(os.Environ(), "OLLAMA_URL="+srv.URL, "OLLAMA_MODEL=", "OLLAMA_EMBED_MODELS=", "OLLAMA_NUM_THREAD=",
				"NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
			b, err := cmd.CombinedOutput()
			if (err != nil) != tt.fails {
				t.Fatalf("error = %v, want a failure: %v\n%s", err, tt.fails, b)
			}
			// Three models pulled and copied, and the chat model loaded.
			if !tt.fails && (requests.Load() != 7 || !strings.Contains(string(b), "ready: harness/qwen3-1.7b harness/embeddinggemma,harness/qwen3-embedding-0.6b\n")) {
				t.Errorf("%d requests answered, want 7\n%s", requests.Load(), b)
			}
		})
	}
}

func TestHarnessModelSpeedCheck(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("the harness scripts need %s: %v", tool, err)
		}
	}
	fn := harnessFunctions(t, "model_speed", "check_model_speed")

	slowError := "harness: not ready: Railway's host is too slow::"
	tests := []struct {
		name   string
		rates  []float64
		floor  string // OLLAMA_MIN_TOKENS_PER_SEC; empty keeps the default
		exit   int
		probes int
		want   []string
		reject []string
	}{
		{
			name: "a fast host goes on at once", rates: []float64{14.2}, probes: 1,
			want:   []string{"harness: harness/qwen3-1.7b generates 14 tokens a second; the journey needs 8"},
			reject: []string{"slept", "not ready"},
		},
		{
			name: "a host that recovers goes on after a minute", rates: []float64{5.1, 9}, probes: 2,
			want:   []string{"generates 5 tokens a second", "slept 60", "generates 9 tokens a second"},
			reject: []string{"not ready"},
		},
		{
			name: "a host that stays slow fails naming the host", rates: []float64{5.05, 3.3, 2.2}, exit: 1, probes: 3,
			want: []string{slowError + "Ollama generated 2 tokens a second, under the 8 the journey needs"},
		},
		{
			name: "a missed answer is measured again", rates: []float64{-1, 20}, probes: 2,
			want:   []string{"harness: Ollama did not answer the speed check", "generates 20 tokens a second"},
			reject: []string{"not ready"},
		},
		{
			name: "an Ollama that never answers fails as such", rates: []float64{-1}, exit: 1, probes: 3,
			want:   []string{"harness: not ready: Ollama did not answer::"},
			reject: []string{slowError},
		},
		{
			name: "the floor comes from the service's variable", rates: []float64{14}, floor: "20", exit: 1, probes: 3,
			want: []string{"the journey needs 20", slowError + "Ollama generated 14 tokens a second, under the 20"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ollama := &fakeOllama{rates: tt.rates}
			srv := httptest.NewServer(ollama)
			defer srv.Close()

			// The script runs under these options; sleep only reports.
			script := "set -euo pipefail\nsleep() { echo \"slept $1\"; }\n" + fn +
				"chat=harness/qwen3-1.7b\ncheck_model_speed\necho journey starts\n"
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(),
				"OLLAMA_URL="+srv.URL, "OLLAMA_MIN_TOKENS_PER_SEC="+tt.floor,
				"NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
			out, err := cmd.CombinedOutput()
			exit := 0
			if ee := (*exec.ExitError)(nil); errors.As(err, &ee) {
				exit = ee.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			log := string(out)

			if exit != tt.exit {
				t.Errorf("exit = %d, want %d\n%s", exit, tt.exit, log)
			}
			if goesOn := strings.Contains(log, "journey starts"); goesOn != (tt.exit == 0) {
				t.Errorf("journey starts = %v, want %v\n%s", goesOn, tt.exit == 0, log)
			}
			for _, s := range tt.want {
				if !strings.Contains(log, s) {
					t.Errorf("output lacks %q\n%s", s, log)
				}
			}
			for _, s := range tt.reject {
				if strings.Contains(log, s) {
					t.Errorf("output has %q\n%s", s, log)
				}
			}
			if len(ollama.probes) != tt.probes {
				t.Fatalf("Ollama got %d probes, want %d\n%s", len(ollama.probes), tt.probes, log)
			}
			// Every probe asks the chat model for the same short, capped reply.
			for _, p := range ollama.probes {
				opts, _ := p["options"].(map[string]any)
				if got := fmt.Sprint(p["model"], " ", p["stream"], " ", opts["num_predict"]); got != "harness/qwen3-1.7b false 64" {
					t.Errorf("probe = %v, want the chat model, not streamed, 64 tokens", p)
				}
			}
		})
	}
}

// scripts/harness.sh sends a suite again while the service is busy or when the
// suite found the harness not ready, and after no other failure. This runs
// it against a fake run service with sleep stubbed.
func TestHarnessSendsAgainOnlyWhenNotReady(t *testing.T) {
	const (
		busy     = "busy"
		slow     = "harness: not ready: Railway's host is too slow::Ollama generated 2 tokens a second\nmake: *** Error 1\nharness: exit 2\n"
		failed   = "--- FAIL: TestChat\nharness: exit 2\n"
		passed   = "ok\nharness: exit 0\n"
		slowText = "::error title=Railway's host is too slow::Ollama generated 2 tokens a second"
	)
	tests := []struct {
		name    string
		replies []string // one per upload; the last repeats
		wait    string   // HARNESS_WAIT; empty keeps the default
		exit    int
		uploads int
		want    []string
		reject  []string
	}{
		{name: "a suite that passes", replies: []string{passed}, uploads: 1, reject: []string{"slept", "::error"}},
		{name: "a failed test is final", replies: []string{failed, passed}, exit: 2, uploads: 1, reject: []string{"slept", "::error"}},
		{name: "a cut stream is final", replies: []string{"ok\n", passed}, exit: 1, uploads: 1, reject: []string{"slept"}},
		{name: "a busy service", replies: []string{busy, passed}, uploads: 2, want: []string{"slept 30"}},
		{name: "a slow host that recovers", replies: []string{slow, busy, slow, passed}, uploads: 4, want: []string{"slept 300", "slept 30\n"}, reject: []string{"::error"}},
		{name: "a test that fails once the host recovers", replies: []string{slow, failed, passed}, exit: 2, uploads: 2, reject: []string{"::error"}},
		{name: "a host that stays slow", replies: []string{slow}, wait: "60", exit: 2, uploads: 1, want: []string{slowText}, reject: []string{"slept"}},
	}
	script, err := filepath.Abs("scripts/harness.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var uploads atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reply := tt.replies[min(int(uploads.Add(1)), len(tt.replies))-1]
				if r.URL.String() != "/runs?suite=plex-journey" || r.Header.Get("Authorization") != "Bearer test-key" {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				if reply == busy {
					http.Error(w, busy, http.StatusConflict)
					return
				}
				_, _ = io.WriteString(w, reply)
			}))
			defer srv.Close()

			// A small repository to upload, and a sleep that only reports.
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "sleep"), []byte("#!/bin/sh\necho \"slept $1\"\n"), 0o700); err != nil { //nolint:gosec // G306: the script runs it
				t.Fatal(err)
			}
			if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
				t.Fatalf("git init: %v\n%s", err, out)
			}
			cmd := exec.Command("bash", script, "plex-journey")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"),
				"HARNESS_URL="+srv.URL, "HARNESS_KEY=test-key", "HARNESS_WAIT="+tt.wait,
				"NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
			b, _ := cmd.CombinedOutput()
			log := string(b)

			if got := cmd.ProcessState.ExitCode(); got != tt.exit {
				t.Errorf("exit = %d, want %d\n%s", got, tt.exit, log)
			}
			if got := int(uploads.Load()); got != tt.uploads {
				t.Errorf("%d uploads, want %d\n%s", got, tt.uploads, log)
			}
			for _, s := range tt.want {
				if !strings.Contains(log, s) {
					t.Errorf("output lacks %q\n%s", s, log)
				}
			}
			for _, s := range tt.reject {
				if strings.Contains(log, s) {
					t.Errorf("output has %q\n%s", s, log)
				}
			}
		})
	}
}
