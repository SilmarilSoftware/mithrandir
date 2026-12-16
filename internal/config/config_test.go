package config

import (
	"encoding/base64"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// testKey is a valid deployment key: base64 of 32 bytes.
var testKey = base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

func envMap(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestLoad(t *testing.T) {
	required := map[string]string{
		"MITHRANDIR_SERVER_PUBLIC_URL": "https://mithrandir.example.com",
		"MITHRANDIR_DEPLOYMENT_KEY":    testKey,
	}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range required {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	tests := []struct {
		name string
		env  map[string]string
		want Config
	}{
		{
			name: "defaults",
			env:  required,
			want: Config{
				Server: Server{
					Address:        ":8080",
					PublicURL:      "https://mithrandir.example.com",
					TrustedProxies: []string{},
				},
				Database:      Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:        Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
				DeploymentKey: Secret(testKey),
			},
		},
		{
			name: "environment sets every variable",
			env: map[string]string{
				"MITHRANDIR_SERVER_ADDRESS":             ":2222",
				"MITHRANDIR_SERVER_PUBLIC_URL":          "https://from-env.example.com",
				"MITHRANDIR_SERVER_TRUSTED_PROXIES":     "172.16.0.0/12, 10.0.0.2",
				"MITHRANDIR_DATABASE_PATH":              "env.db",
				"MITHRANDIR_DATABASE_MIGRATE_ON_START":  "false",
				"MITHRANDIR_MODELS_BUILTIN_DIR":         "/env/minilm",
				"MITHRANDIR_DEMO":                       "true",
				"MITHRANDIR_DEPLOYMENT_KEY":             testKey,
				"OTEL_EXPORTER_OTLP_ENDPOINT":           "http://standard:4318",
				"MITHRANDIR_UNRELATED_SETTING_IS_FINE":  "x",
				"MITHRANDIR_DEPLOYMENT_KEY_IS_NOT_THIS": "x",
			},
			want: Config{
				Server: Server{
					Address:        ":2222",
					PublicURL:      "https://from-env.example.com",
					TrustedProxies: []string{"172.16.0.0/12", "10.0.0.2"},
				},
				Database:      Database{Path: "env.db", MigrateOnStart: false},
				Models:        Models{BuiltinDir: "/env/minilm"},
				OTel:          OTel{ExporterOTLPEndpoint: "http://standard:4318"},
				DeploymentKey: Secret(testKey),
				Demo:          true,
			},
		},
		{
			name: "empty environment value leaves the setting alone",
			env:  with(map[string]string{"MITHRANDIR_SERVER_ADDRESS": ""}),
			want: Config{
				Server: Server{
					Address:        ":8080",
					PublicURL:      "https://mithrandir.example.com",
					TrustedProxies: []string{},
				},
				Database:      Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:        Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
				DeploymentKey: Secret(testKey),
			},
		},
		{
			name: "PORT sets the listen port when no address is configured",
			env:  with(map[string]string{"PORT": "5123"}),
			want: Config{
				Server: Server{
					Address:        ":5123",
					PublicURL:      "https://mithrandir.example.com",
					TrustedProxies: []string{},
				},
				Database:      Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:        Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
				DeploymentKey: Secret(testKey),
			},
		},
		{
			name: "MITHRANDIR_SERVER_ADDRESS wins over PORT",
			env:  with(map[string]string{"PORT": "5123", "MITHRANDIR_SERVER_ADDRESS": "127.0.0.1:9000"}),
			want: Config{
				Server: Server{
					Address:        "127.0.0.1:9000",
					PublicURL:      "https://mithrandir.example.com",
					TrustedProxies: []string{},
				},
				Database:      Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:        Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
				DeploymentKey: Secret(testKey),
			},
		},
		{
			name: "no deployment key: the app reads or makes deployment.key beside the database",
			env:  map[string]string{"MITHRANDIR_SERVER_PUBLIC_URL": "https://mithrandir.example.com"},
			want: Config{
				Server: Server{
					Address:        ":8080",
					PublicURL:      "https://mithrandir.example.com",
					TrustedProxies: []string{},
				},
				Database: Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:   Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
			},
		},
		{
			name: "demo mode needs no public URL or deployment key",
			env:  map[string]string{"MITHRANDIR_DEMO": "1"},
			want: Config{
				Server:   Server{Address: ":8080", TrustedProxies: []string{}},
				Database: Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:   Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
				Demo:     true,
			},
		},
		{
			name: "the public demo turns demo mode on",
			env:  map[string]string{"MITHRANDIR_PUBLIC_DEMO": "true"},
			want: Config{
				Server:     Server{Address: ":8080", TrustedProxies: []string{}},
				Database:   Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:     Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
				Demo:       true,
				PublicDemo: true,
			},
		},
		{
			// Mithrandir learns its address when the first admin claims it,
			// and generates the deployment key on first start.
			name: "no public URL and no demo mode pass validation",
			env:  map[string]string{},
			want: Config{
				Server:   Server{Address: ":8080", TrustedProxies: []string{}},
				Database: Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:   Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
			},
		},
		{
			name: "the standard OTLP endpoint variable sets the endpoint",
			env:  map[string]string{"MITHRANDIR_DEMO": "1", "OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318"},
			want: Config{
				Server:   Server{Address: ":8080", TrustedProxies: []string{}},
				Database: Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:   Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
				OTel:     OTel{ExporterOTLPEndpoint: "http://collector:4318"},
				Demo:     true,
			},
		},
		{
			name: "loopback public URL may use plain HTTP",
			env:  with(map[string]string{"MITHRANDIR_SERVER_PUBLIC_URL": "http://127.0.0.1:8080"}),
			want: Config{
				Server: Server{
					Address:        ":8080",
					PublicURL:      "http://127.0.0.1:8080",
					TrustedProxies: []string{},
				},
				Database:      Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:        Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
				DeploymentKey: Secret(testKey),
			},
		},
		{
			name: "LAN public URL may use plain HTTP",
			env:  with(map[string]string{"MITHRANDIR_SERVER_PUBLIC_URL": "http://tower.local:8080"}),
			want: Config{
				Server: Server{
					Address:        ":8080",
					PublicURL:      "http://tower.local:8080",
					TrustedProxies: []string{},
				},
				Database:      Database{Path: "data/mithrandir.db", MigrateOnStart: true},
				Models:        Models{BuiltinDir: "models/granite-embedding-small-english-r2"},
				DeploymentKey: Secret(testKey),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(envMap(tt.env))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Load =\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

func TestLoadReadsNoFile(t *testing.T) {
	// A config file where the old default looked for one is ignored.
	dir := t.TempDir()
	t.Chdir(dir)
	body := "server:\n  address: \":9999\"\ndemo: true\ndatabase:\n  path: file.db\n"
	if err := os.WriteFile(filepath.Join(dir, "mithrandir.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(envMap(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := Defaults(); !reflect.DeepEqual(got, want) {
		t.Errorf("Load with a mithrandir.yaml present =\n%+v\nwant the defaults\n%+v", got, want)
	}
}

func TestLoadValidationFailures(t *testing.T) {
	// A key-shaped secret that must never be echoed back.
	wrongLengthKey := base64.StdEncoding.EncodeToString([]byte("too-short-secret-value"))
	const notBase64 = "not base64 at all: s3cr3t!"

	tests := []struct {
		name     string
		env      map[string]string
		wantErr  []string // each must appear in the error text
		noSecret string   // must not appear in the error text
	}{
		{
			name: "PORT must be a port number",
			env: map[string]string{
				"MITHRANDIR_SERVER_PUBLIC_URL": "https://m.example.com",
				"MITHRANDIR_DEPLOYMENT_KEY":    testKey,
				"PORT":                         "eighty",
			},
			wantErr: []string{"PORT", "eighty"},
		},
		{
			name:     "OTLP endpoint must be an http or https URL",
			env:      map[string]string{"MITHRANDIR_DEMO": "1", "OTEL_EXPORTER_OTLP_ENDPOINT": "collector:4318/user:s3cret"},
			wantErr:  []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "http or https"},
			noSecret: "s3cret",
		},
		{
			name: "deployment key is not base64",
			env: map[string]string{
				"MITHRANDIR_SERVER_PUBLIC_URL": "https://m.example.com",
				"MITHRANDIR_DEPLOYMENT_KEY":    notBase64,
			},
			wantErr:  []string{"MITHRANDIR_DEPLOYMENT_KEY", "32 bytes"},
			noSecret: notBase64,
		},
		{
			name: "deployment key has the wrong length",
			env: map[string]string{
				"MITHRANDIR_SERVER_PUBLIC_URL": "https://m.example.com",
				"MITHRANDIR_DEPLOYMENT_KEY":    wrongLengthKey,
			},
			wantErr:  []string{"MITHRANDIR_DEPLOYMENT_KEY", "32 bytes"},
			noSecret: wrongLengthKey,
		},
		{
			name: "demo mode still checks a deployment key that is set",
			env: map[string]string{
				"MITHRANDIR_DEMO":           "true",
				"MITHRANDIR_DEPLOYMENT_KEY": wrongLengthKey,
			},
			wantErr:  []string{"MITHRANDIR_DEPLOYMENT_KEY"},
			noSecret: wrongLengthKey,
		},
		{
			name: "public URL is not HTTPS",
			env: map[string]string{
				"MITHRANDIR_SERVER_PUBLIC_URL": "http://mithrandir.example.com",
				"MITHRANDIR_DEPLOYMENT_KEY":    testKey,
			},
			wantErr: []string{"MITHRANDIR_SERVER_PUBLIC_URL", "HTTPS"},
		},
		{
			name: "public URL has a path",
			env: map[string]string{
				"MITHRANDIR_SERVER_PUBLIC_URL": "https://m.example.com/mithrandir",
				"MITHRANDIR_DEPLOYMENT_KEY":    testKey,
			},
			wantErr: []string{"MITHRANDIR_SERVER_PUBLIC_URL", "origin"},
		},
		{
			name: "public URL is relative",
			env: map[string]string{
				"MITHRANDIR_SERVER_PUBLIC_URL": "m.example.com",
				"MITHRANDIR_DEPLOYMENT_KEY":    testKey,
			},
			wantErr: []string{"MITHRANDIR_SERVER_PUBLIC_URL", "origin"},
		},
		{
			name: "trusted proxy is not an IP or CIDR",
			env: map[string]string{
				"MITHRANDIR_SERVER_PUBLIC_URL":      "https://m.example.com",
				"MITHRANDIR_DEPLOYMENT_KEY":         testKey,
				"MITHRANDIR_SERVER_TRUSTED_PROXIES": "10.0.0.1,proxy.local",
			},
			wantErr: []string{"MITHRANDIR_SERVER_TRUSTED_PROXIES", "proxy.local"},
		},
		{
			name:    "blank listener address",
			env:     map[string]string{"MITHRANDIR_DEMO": "true", "MITHRANDIR_SERVER_ADDRESS": " "},
			wantErr: []string{"MITHRANDIR_SERVER_ADDRESS"},
		},
		{
			name:    "blank database path",
			env:     map[string]string{"MITHRANDIR_DEMO": "true", "MITHRANDIR_DATABASE_PATH": " "},
			wantErr: []string{"MITHRANDIR_DATABASE_PATH"},
		},
		{
			name:    "bad boolean in environment",
			env:     map[string]string{"MITHRANDIR_DEMO": "sometimes"},
			wantErr: []string{"MITHRANDIR_DEMO", "sometimes"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(envMap(tt.env))
			if err == nil {
				t.Fatal("Load succeeded, want an error")
			}
			for _, want := range tt.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
			if tt.noSecret != "" && strings.Contains(err.Error(), tt.noSecret) {
				t.Errorf("error leaks the deployment key: %q", err)
			}
		})
	}
}

func TestSecretIsRedacted(t *testing.T) {
	const raw = "super-secret-deployment-key"
	s := Secret(raw)
	cfg := Config{DeploymentKey: s}

	outputs := map[string]string{
		"%v":       fmt.Sprintf("%v", s),
		"%s":       fmt.Sprintf("%s", s),
		"%q":       fmt.Sprintf("%q", s),
		"%x":       fmt.Sprintf("%x", s),
		"%#v":      fmt.Sprintf("%#v", s),
		"%+v cfg":  fmt.Sprintf("%+v", cfg),
		"%#v cfg":  fmt.Sprintf("%#v", cfg),
		"String()": s.String(),
	}
	var logged strings.Builder
	logger := slog.New(slog.NewJSONHandler(&logged, nil))
	logger.Info("loaded", "key", s, "config", cfg)
	outputs["slog"] = logged.String()

	hexRaw := fmt.Sprintf("%x", raw)
	for name, out := range outputs {
		if strings.Contains(out, raw) || strings.Contains(out, hexRaw) {
			t.Errorf("%s leaks the secret: %s", name, out)
		}
	}
	if s.Reveal() != raw {
		t.Errorf("Reveal() = %q, want the raw value", s.Reveal())
	}
}

func TestLoopbackPlexAllowedOnlyInDemoOrTestMode(t *testing.T) {
	base := map[string]string{
		"MITHRANDIR_SERVER_PUBLIC_URL": "https://m.example.com",
		"MITHRANDIR_DEPLOYMENT_KEY":    testKey,
	}
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"default", nil, false},
		{"demo mode", map[string]string{"MITHRANDIR_DEMO": "true"}, true},
		{"test setting without test mode", map[string]string{"MITHRANDIR_TESTING_ALLOW_LOOPBACK_PLEX": "true"}, false},
		{"test mode without the setting", map[string]string{"MITHRANDIR_TEST_MODE": "1"}, false},
		{"test setting in test mode", map[string]string{"MITHRANDIR_TESTING_ALLOW_LOOPBACK_PLEX": "true", "MITHRANDIR_TEST_MODE": "1"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{}
			for k, v := range base {
				env[k] = v
			}
			for k, v := range tt.env {
				env[k] = v
			}
			cfg, err := Load(envMap(env))
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.LoopbackPlexAllowed(); got != tt.want {
				t.Errorf("LoopbackPlexAllowed() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTestPlexTVURLNeedsTestMode(t *testing.T) {
	const fake = "http://127.0.0.1:4190"
	for _, tt := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"without test mode", map[string]string{"MITHRANDIR_TESTING_PLEX_TV_URL": fake}, ""},
		{"in test mode", map[string]string{"MITHRANDIR_TESTING_PLEX_TV_URL": fake, "MITHRANDIR_TEST_MODE": "1"}, fake},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load(envMap(tt.env))
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.TestPlexTVURL(); got != tt.want {
				t.Errorf("TestPlexTVURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidateAddressPlainHTTP(t *testing.T) {
	for _, tt := range []struct {
		origin string
		ok     bool
	}{
		{"https://mithrandir.example.com", true},
		{"https://203.0.113.7", true},
		{"http://localhost:8080", true},
		{"http://127.0.0.1:8080", true},
		{"http://[::1]:8080", true},
		{"http://192.168.1.10:8080", true},
		{"http://10.0.0.5", true},
		{"http://172.16.4.2:8080", true},
		{"http://[fd12:3456::1]:8080", true},
		{"http://169.254.10.1", true},
		{"http://[fe80::1]:8080", true},
		{"http://tower:8080", true},
		{"http://TOWER.local:8080", true},
		{"http://tower.lan", true},
		{"http://mithrandir.home.arpa", true},
		{"http://nas.internal:8080", true},
		{"http://mithrandir.example.com", false},
		{"http://203.0.113.7:8080", false},
		{"http://172.32.0.1", false},
		{"http://[2001:db8::1]", false},
		{"http://local", true},
		{"http://notlocal.com", false},
		{"http://tower.local.example.com", false},
		{"http://100.64.0.1", false},
	} {
		t.Run(tt.origin, func(t *testing.T) {
			err := ValidateAddress(tt.origin)
			if (err == nil) != tt.ok {
				t.Errorf("ValidateAddress(%q) = %v, want ok %v", tt.origin, err, tt.ok)
			}
			if !tt.ok && err != nil && !strings.Contains(err.Error(), "HTTPS") {
				t.Errorf("error %q does not say HTTPS", err)
			}
		})
	}
}

func TestEveryRemovedVariableLogsOneWarning(t *testing.T) {
	t.Parallel()
	cfg, err := Load(envMap(map[string]string{"MITHRANDIR_DEMO": "1"}))
	if err != nil {
		t.Fatal(err)
	}
	if w := cfg.Warnings(); len(w) != 0 {
		t.Errorf("Warnings with nothing removed set = %q, want none", w)
	}

	tests := []struct {
		name        string
		replacement string
	}{
		{"MITHRANDIR_SYNC_INTERVAL", "Settings > Libraries"},
		{"MITHRANDIR_METRICS_ENABLED", "Settings > Monitoring"},
		{"MITHRANDIR_METRICS_TOKEN", "Settings > Monitoring"},
		{"MITHRANDIR_OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_ENDPOINT"},
	}
	if len(tests) != len(removedVariables) {
		t.Fatalf("test covers %d removed variables, the list has %d", len(tests), len(removedVariables))
	}
	all := map[string]string{"MITHRANDIR_DEMO": "1"}
	for _, tt := range tests {
		// A value that would fail validation if it were still read.
		all[tt.name] = "not a valid value"
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load(envMap(map[string]string{"MITHRANDIR_DEMO": "1", tt.name: "not a valid value"}))
			if err != nil {
				t.Fatalf("Load with %s set: %v", tt.name, err)
			}
			w := cfg.Warnings()
			if len(w) != 1 || !strings.Contains(w[0], tt.name) || !strings.Contains(w[0], tt.replacement) {
				t.Errorf("Warnings with %s set = %q, want one naming it and %s", tt.name, w, tt.replacement)
			}
			if cfg.OTel.ExporterOTLPEndpoint != "" {
				t.Errorf("OTLP endpoint = %q, want unset", cfg.OTel.ExporterOTLPEndpoint)
			}
		})
	}
	cfg, err = Load(envMap(all))
	if err != nil {
		t.Fatal(err)
	}
	if w := cfg.Warnings(); len(w) != len(tests) {
		t.Errorf("Warnings with every removed variable set = %q, want %d", w, len(tests))
	}
}
