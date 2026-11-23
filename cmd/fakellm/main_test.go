package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string
	}{
		{"missing script", []string{"-script", "does-not-exist.json", "-addr", "127.0.0.1:0"}, 1, "does-not-exist.json"},
		{"bad flag", []string{"-nope"}, 2, "flag provided but not defined"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), tt.args, &stdout, &stderr)
			if code != tt.wantCode || !strings.Contains(stderr.String(), tt.wantErr) {
				t.Errorf("run = %d, stderr %q; want %d and %q", code, stderr.String(), tt.wantCode, tt.wantErr)
			}
		})
	}

	t.Run("serves until cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // already done: run starts, then shuts down cleanly
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"-script", "../../testdata/fakellm/draft-silent-comedy.json", "-addr", "127.0.0.1:0"}, &stdout, &stderr)
		if code != 0 || !strings.Contains(stdout.String(), "listening on") {
			t.Errorf("run = %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
		}
	})
}
