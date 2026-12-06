package app

import (
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/config"
)

func TestPlexGuardAllowsLoopbackOnlyForDemoOrOptedInTestMode(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"real setup", map[string]string{}, false},
		{"opt-in without test mode", map[string]string{"MITHRANDIR_TESTING_ALLOW_LOOPBACK_PLEX": "1"}, false},
		{"test mode without opt-in", map[string]string{"MITHRANDIR_TEST_MODE": "1"}, false},
		{"test mode with opt-in", map[string]string{"MITHRANDIR_TEST_MODE": "1", "MITHRANDIR_TESTING_ALLOW_LOOPBACK_PLEX": "1"}, true},
		{"demo", map[string]string{"MITHRANDIR_DEMO": "1"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := config.Load(func(k string) (string, bool) { v, ok := tt.env[k]; return v, ok })
			if err != nil {
				t.Fatal(err)
			}
			if got := plexGuard(cfg).AllowLoopback; got != tt.want {
				t.Fatalf("AllowLoopback = %v, want %v", got, tt.want)
			}
		})
	}
}
