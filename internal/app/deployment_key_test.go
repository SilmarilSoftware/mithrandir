package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// keyConfig is the real setup with no deployment key variable, so the app
// keeps its key in deployment.key beside the database.
func keyConfig(t *testing.T) (config.Config, string) {
	t.Helper()
	cfg := realConfig(t, t.TempDir())
	cfg.DeploymentKey = ""
	return cfg, filepath.Join(filepath.Dir(cfg.Database.Path), "deployment.key")
}

// startupError runs the app until it serves, then stops it. It returns what
// Run logged and Run's error, which is nil when startup succeeded.
func startupError(t *testing.T, cfg config.Config) (string, error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err = Run(ctx, cfg, Options{
		Clock:    func() time.Time { return time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC) },
		NewID:    func() string { return "id" },
		Logger:   slog.New(slog.NewTextHandler(&logs, nil)),
		Listener: ln,
		OnServe:  func(Info) { cancel() },
	})
	return logs.String(), err
}

// saveSealedConnection saves a Plex connection whose token is sealed under
// the key in keyFile, as the app would, and returns the sealed token.
func saveSealedConnection(t *testing.T, cfg config.Config, keyFile string) seal.Sealed {
	t.Helper()
	sealer := sealerFromFile(t, keyFile)
	sealed, err := sealer.Seal([]byte("server-token"), seal.AD{Table: "plex_connections", Column: "server_token_sealed", ID: "conn-1"})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := runOnce(t, cfg)
	ctx := context.Background()
	u, err := st.UserByPlexUUID(ctx, "plex-admin")
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "conn-1", MachineIdentifier: "pms-1", Role: store.PlexRoleOwner, BaseURL: "https://pms.example",
		EndpointKind: store.EndpointLocal, ServerTokenSealed: sealed, VerifiedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	return sealed
}

func sealerFromFile(t *testing.T, keyFile string) *seal.Sealer {
	t.Helper()
	b, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	s, err := seal.ParseKey(strings.TrimSpace(string(b)), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFirstStartGeneratesTheDeploymentKeyAndARestartReusesIt(t *testing.T) {
	cfg, keyFile := keyConfig(t)
	logs, err := startupError(t, cfg)
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	fi, err := os.Stat(keyFile)
	if err != nil {
		t.Fatalf("deployment.key after the first start: %v", err)
	}
	if mode := fi.Mode().Perm(); mode != 0o600 {
		t.Errorf("deployment.key mode = %o, want 600", mode)
	}
	key, _ := os.ReadFile(keyFile)
	if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "back it up") {
		t.Errorf("first start logs no warning to back up the generated key:\n%s", logs)
	}
	if strings.Contains(logs, strings.TrimSpace(string(key))) {
		t.Error("the generated key is in the log")
	}

	sealed := saveSealedConnection(t, cfg, keyFile)
	if logs, err := startupError(t, cfg); err != nil {
		t.Fatalf("restart: %v\n%s", err, logs)
	}
	again, _ := os.ReadFile(keyFile)
	if !bytes.Equal(again, key) {
		t.Fatal("the restart replaced deployment.key")
	}
	got, err := sealerFromFile(t, keyFile).Open(sealed, seal.AD{Table: "plex_connections", Column: "server_token_sealed", ID: "conn-1"})
	if err != nil || string(got) != "server-token" {
		t.Errorf("sealed token after the restart = %q, %v; want it to open", got, err)
	}
}

func TestAMissingKeyFileFailsStartupOnceSecretsAreSaved(t *testing.T) {
	cfg, keyFile := keyConfig(t)
	if _, err := startupError(t, cfg); err != nil {
		t.Fatalf("first start: %v", err)
	}
	saveSealedConnection(t, cfg, keyFile)
	if err := os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	_, err := startupError(t, cfg)
	if err == nil || !strings.Contains(err.Error(), "deployment key is missing") || !strings.Contains(err.Error(), keyFile) {
		t.Fatalf("start without the key file = %v; want the missing-key message naming %s", err, keyFile)
	}
	if _, statErr := os.Stat(keyFile); !os.IsNotExist(statErr) {
		t.Error("startup generated a new key over saved secrets")
	}
}

func TestAWrongKeyFailsStartupWithoutShowingIt(t *testing.T) {
	other := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	tests := []struct {
		name string
		use  func(t *testing.T, cfg *config.Config, keyFile string)
	}{
		{"in the variable", func(t *testing.T, cfg *config.Config, keyFile string) {
			if err := os.Remove(keyFile); err != nil {
				t.Fatal(err)
			}
			cfg.DeploymentKey = config.Secret(other)
		}},
		{"in the file", func(t *testing.T, _ *config.Config, keyFile string) {
			if err := os.WriteFile(keyFile, []byte(other+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, keyFile := keyConfig(t)
			if _, err := startupError(t, cfg); err != nil {
				t.Fatalf("first start: %v", err)
			}
			tt.use(t, &cfg, keyFile)
			logs, err := startupError(t, cfg)
			if err == nil || !strings.Contains(err.Error(), "the deployment key does not match this database") {
				t.Fatalf("start with another key = %v; want the mismatch message", err)
			}
			if strings.Contains(err.Error(), other) || strings.Contains(logs, other) {
				t.Error("the key is in the error or the log")
			}
		})
	}
}

func TestTheCheckValueDecidesBetweenTheVariableAndTheFile(t *testing.T) {
	cfg, keyFile := keyConfig(t)
	if _, err := startupError(t, cfg); err != nil {
		t.Fatalf("first start: %v", err)
	}
	right, _ := os.ReadFile(keyFile)
	stale := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	tests := []struct{ variable, file, want string }{
		{strings.TrimSpace(string(right)), stale + "\n", "using MITHRANDIR_DEPLOYMENT_KEY"},
		{stale, string(right), "using deployment.key"},
	}
	for _, tt := range tests {
		cfg.DeploymentKey = config.Secret(tt.variable)
		if err := os.WriteFile(keyFile, []byte(tt.file), 0o600); err != nil {
			t.Fatal(err)
		}
		logs, err := startupError(t, cfg)
		if err != nil {
			t.Fatalf("start with differing keys: %v", err)
		}
		if !strings.Contains(logs, tt.want) {
			t.Errorf("logs do not say %q:\n%s", tt.want, logs)
		}
	}
}

func TestAnUnwritableDataDirFailsStartup(t *testing.T) {
	cfg, _ := keyConfig(t)
	dir := filepath.Dir(cfg.Database.Path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o750) })
	if f, err := os.CreateTemp(dir, "probe"); err == nil {
		// Root ignores permission bits; a data directory below a regular
		// file cannot be written by anyone.
		_ = f.Close()
		_ = os.Remove(f.Name())
		blocker := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		dir = filepath.Join(blocker, "data")
		cfg.Database.Path = filepath.Join(dir, "mithrandir.db")
	}
	_, err := startupError(t, cfg)
	if err == nil || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "user ID "+strconv.Itoa(os.Getuid())) {
		t.Fatalf("start with an unwritable data dir = %v; want it to name %s and the user ID", err, dir)
	}
}
