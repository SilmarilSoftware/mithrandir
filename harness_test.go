package mithrandir_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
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

func TestHarnessModelSpeedCheck(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("the harness scripts need %s: %v", tool, err)
		}
	}
	fn := regexp.MustCompile(`(?ms)^check_model_speed\(\) \{\n.*?^\}\n`).
		FindString(readText(t, "scripts/harness-suite.sh"))
	if fn == "" {
		t.Fatal("scripts/harness-suite.sh has no check_model_speed function")
	}

	slowError := "::error title=Railway's host is too slow::"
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
			reject: []string{"slept", "::error"},
		},
		{
			name: "a host that recovers goes on after a minute", rates: []float64{5.1, 9}, probes: 2,
			want:   []string{"generates 5 tokens a second", "slept 60", "generates 9 tokens a second"},
			reject: []string{"::error"},
		},
		{
			name: "a host that stays slow fails naming the host", rates: []float64{5.05, 3.3, 2.2}, exit: 1, probes: 3,
			want: []string{slowError + "Ollama generated 2 tokens a second, under the 8 the journey needs"},
		},
		{
			name: "a missed answer is measured again", rates: []float64{-1, 20}, probes: 2,
			want:   []string{"harness: Ollama did not answer the speed check", "generates 20 tokens a second"},
			reject: []string{"::error"},
		},
		{
			name: "an Ollama that never answers fails as such", rates: []float64{-1}, exit: 1, probes: 3,
			want:   []string{"::error title=Ollama did not answer::"},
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
