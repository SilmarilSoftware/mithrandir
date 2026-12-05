package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/app"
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
			name: "invalid config", env: map[string]string{"MITHRANDIR_SERVER_PUBLIC_URL": "http://mithrandir.example.com"},
			wantCode: 1, wantStderr: "MITHRANDIR_SERVER_PUBLIC_URL",
		},
		{name: "config flag removed", args: []string{"--config", "mithrandir.yaml"}, wantCode: 2, wantStderr: "--config was removed"},
		{name: "config flag removed, one dash", args: []string{"-config=/config/m.yaml"}, wantCode: 2, wantStderr: "README"},
		{name: "config flag after demo", args: []string{"--demo", "--config=m.yaml"}, wantCode: 2, wantStderr: "there is no config file"},
		{name: "unknown flag", args: []string{"--nope"}, wantCode: 2, wantStderr: "flag provided but not defined"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(context.Background(), tt.args, env(tt.env), &stdout, &stderr, app.Options{}); got != tt.wantCode {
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
	code := run(ctx, []string{"--demo"}, env(map[string]string{
		"MITHRANDIR_SERVER_ADDRESS": "127.0.0.1:0",
	}), &stdout, &stderr, app.Options{})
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
	}), &stdout, &stderr, app.Options{})
	if code != 0 || !strings.Contains(stderr.String(), `"msg":"serving"`) {
		t.Errorf("run = %d, stderr %q", code, stderr.String())
	}
}

// The standard install sets nothing but where the database lives (the image
// sets MITHRANDIR_DATABASE_PATH itself): no config file, no other variable.
func TestRunStartsWithOnlyTheDatabasePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	// The default listen address is :8080; listen on a free port instead so
	// the test environment has only the database path.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	code := run(ctx, nil, env(map[string]string{
		"MITHRANDIR_DATABASE_PATH": filepath.Join(dir, "config", "mithrandir.db"),
	}), &stdout, &stderr, app.Options{Listener: ln})
	if code != 0 || !strings.Contains(stderr.String(), `"msg":"serving"`) {
		t.Fatalf("run = %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "sign in with the Plex account that owns your Plex server") {
		t.Errorf("startup did not say how to become the admin: %q", stderr.String())
	}
	if strings.Contains(stderr.String(), "no longer read") {
		t.Errorf("startup warned about a removed variable with none set: %q", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "config", "deployment.key")); err != nil {
		t.Errorf("deployment.key beside the database: %v", err)
	}
}
