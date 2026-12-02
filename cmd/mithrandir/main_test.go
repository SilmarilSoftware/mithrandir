package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		env        map[string]string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "version", args: []string{"--version"}, wantCode: 0, wantStdout: "mithrandir dev (none)"},
		{
			name: "invalid config", args: []string{"--config", "does-not-exist.yaml"},
			env:      map[string]string{"MITHRANDIR_SERVER_PUBLIC_URL": "http://mithrandir.example.com"},
			wantCode: 1, wantStderr: "server.public_url",
		},
		{name: "unknown flag", args: []string{"--nope"}, wantCode: 2, wantStderr: "flag provided but not defined"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(context.Background(), tt.args, env(tt.env), &stdout, &stderr); got != tt.wantCode {
				t.Errorf("run() = %d, want %d", got, tt.wantCode)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestRunDemoNeedsNoConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	code := run(ctx, []string{"--demo", "--config", "absent.yaml"}, env(map[string]string{
		"MITHRANDIR_SERVER_ADDRESS": "127.0.0.1:0",
	}), &stdout, &stderr)
	if code != 0 || !strings.Contains(stderr.String(), `"msg":"demo mode"`) {
		t.Errorf("run --demo = %d, stderr %q", code, stderr.String())
	}
}

func TestRunServesUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already done: run starts, migrates, then shuts down cleanly
	var stdout, stderr bytes.Buffer
	code := run(ctx, nil, env(map[string]string{
		"MITHRANDIR_DEMO":           "true",
		"MITHRANDIR_SERVER_ADDRESS": "127.0.0.1:0",
		"MITHRANDIR_DATABASE_PATH":  filepath.Join(t.TempDir(), "m.db"),
	}), &stdout, &stderr)
	if code != 0 || !strings.Contains(stderr.String(), `"msg":"serving"`) {
		t.Errorf("run = %d, stderr %q", code, stderr.String())
	}
}
