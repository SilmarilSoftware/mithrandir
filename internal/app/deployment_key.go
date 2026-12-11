package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// keyFileName is the deployment key file in the database's directory, used
// when MITHRANDIR_DEPLOYMENT_KEY is unset.
const keyFileName = "deployment.key"

const keyVariable = "MITHRANDIR_DEPLOYMENT_KEY"

// keyCheck is what the database's check value seals. It is not secret; only
// whether it opens matters.
var (
	keyCheck   = []byte("mithrandir deployment key check")
	keyCheckAD = seal.AD{Table: "deployment_key_check", Column: "check_sealed", ID: "1"}
)

// checkDataDir makes sure the database's directory exists and the process
// can write to it, so a volume owned by another user fails with a hint
// rather than a SQLite error.
func checkDataDir(dir string) error {
	err := os.MkdirAll(dir, 0o750)
	if err == nil {
		var f *os.File
		if f, err = os.CreateTemp(dir, ".write-check-*"); err == nil {
			_ = f.Close()
			err = os.Remove(f.Name())
		}
	}
	if err != nil {
		return fmt.Errorf("the data directory %s is not writable by user ID %d: chown it to that user, or run the container with --user set to its owner: %w",
			dir, os.Getuid(), err)
	}
	return nil
}

// candidateKey is a deployment key and where it came from.
type candidateKey struct {
	from string
	raw  []byte
}

// deploymentSealer returns the sealer for the deployment key. The variable
// wins over deployment.key; when both are set and differ, the one that opens
// the database's check value is used. With neither, a new key is written to
// deployment.key, unless the database already holds sealed values. Demo mode
// keeps a key in memory and touches no file.
func deploymentSealer(ctx context.Context, cfg config.Config, st *store.Store, migrated bool, random io.Reader, log *slog.Logger) (*seal.Sealer, error) {
	if cfg.Demo {
		return newSealer(cfg, random)
	}
	path := filepath.Join(filepath.Dir(cfg.Database.Path), keyFileName)
	var keys []candidateKey
	if cfg.DeploymentKey != "" {
		raw, err := base64.StdEncoding.DecodeString(cfg.DeploymentKey.Reveal())
		if err != nil || len(raw) != seal.KeySize {
			return nil, errors.New(keyVariable + " must be standard base64 of exactly 32 bytes")
		}
		keys = append(keys, candidateKey{from: keyVariable, raw: raw})
	}
	switch b, err := os.ReadFile(path); { //nolint:gosec // G304: the key file path is the app's own setting
	case err == nil:
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		clear(b)
		if err != nil || len(raw) != seal.KeySize {
			return nil, fmt.Errorf("%s must hold standard base64 of exactly 32 bytes", path)
		}
		if len(keys) == 0 || !bytes.Equal(keys[0].raw, raw) {
			keys = append(keys, candidateKey{from: keyFileName, raw: raw})
		}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("read the deployment key: %w", err)
	}

	fresh := false
	if len(keys) == 0 {
		has, err := st.HasSealedValues(ctx)
		if err != nil {
			return nil, err
		}
		if has {
			return nil, fmt.Errorf("the deployment key is missing: %s does not exist and %s is unset, but the database holds secrets sealed under a key. Restore the key file from the backup of this database, or set %s; a new key would not open them",
				path, keyVariable, keyVariable)
		}
		raw, err := generateKeyFile(path, random)
		if err != nil {
			return nil, err
		}
		log.Warn("generated a new deployment key; back it up with the database, because sealed secrets cannot be opened without it", "path", path)
		keys, fresh = []candidateKey{{from: keyFileName, raw: raw}}, true
	}
	defer func() {
		for _, k := range keys {
			clear(k.raw)
		}
	}()

	if !migrated {
		// The check value's table may not exist yet, so the first key is
		// used unchecked until the migrations run.
		if len(keys) > 1 {
			log.Warn("deployment keys differ and migrations are pending, so neither can be checked; using " + keys[0].from)
		}
		return seal.New(keys[0].raw, random)
	}
	check, err := st.DeploymentKeyCheck(ctx)
	if errors.Is(err, store.ErrNotFound) || (err == nil && fresh) {
		sealer, err := seal.New(keys[0].raw, random)
		if err != nil {
			return nil, err
		}
		if len(keys) > 1 {
			log.Warn("the deployment key variable and deployment.key differ and this database has no check value yet; using "+keys[0].from, "path", path)
		}
		sealed, err := sealer.Seal(keyCheck, keyCheckAD)
		if err != nil {
			return nil, err
		}
		return sealer, st.SaveDeploymentKeyCheck(ctx, sealed)
	}
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		sealer, err := seal.New(k.raw, random)
		if err != nil {
			return nil, err
		}
		if got, err := sealer.Open(check, keyCheckAD); err == nil && bytes.Equal(got, keyCheck) {
			if len(keys) > 1 {
				log.Warn("the deployment key variable and deployment.key differ; using "+k.from+", which opens this database", "path", path)
			}
			return sealer, nil
		}
	}
	return nil, errors.New("the deployment key does not match this database: restore the key it was created with, from " + keyVariable + " or " + path)
}

// generateKeyFile writes a new random key to path, readable only by this
// user. It writes a temporary file and renames it, so a crash never leaves
// half a key.
func generateKeyFile(path string, random io.Reader) ([]byte, error) {
	raw := make([]byte, seal.KeySize)
	if _, err := io.ReadFull(random, raw); err != nil {
		return nil, fmt.Errorf("generate the deployment key: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+keyFileName+"-*")
	if err != nil {
		return nil, fmt.Errorf("write the deployment key: %w", err)
	}
	tmp := f.Name()
	err = f.Chmod(0o600)
	if err == nil {
		_, err = f.WriteString(base64.StdEncoding.EncodeToString(raw) + "\n")
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("write the deployment key: %w", err)
	}
	return raw, nil
}
