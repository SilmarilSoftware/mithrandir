// Package app wires the packages together and owns startup and shutdown.
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/httpapi"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/web"
)

// Options carries the app's injected dependencies. Zero values get
// production defaults.
type Options struct {
	Clock  func() time.Time
	NewID  func() string
	Logger *slog.Logger
	// Listener, if set, is used instead of listening on the configured address.
	Listener net.Listener
	// ShutdownTimeout bounds draining in-flight requests. Zero means 10s.
	ShutdownTimeout time.Duration
	// OnServe, if set, is called once the server accepts connections.
	OnServe func()
}

func (o *Options) defaults() {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.NewID == nil {
		o.NewID = randomID
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.ShutdownTimeout == 0 {
		o.ShutdownTimeout = 10 * time.Second
	}
}

// randomID returns 16 random bytes as hex.
func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Run opens the store, migrates it when configured, and serves HTTP until
// ctx is done. Then it stops accepting connections, drains in-flight
// requests and closes the database.
func Run(ctx context.Context, cfg config.Config, opts Options) error {
	opts.defaults()
	log := opts.Logger
	// Startup runs to completion even if a signal arrives, so a migration is
	// never cut off halfway; shutdown starts once the server is up.
	startCtx := context.WithoutCancel(ctx)

	st, err := store.Open(startCtx, cfg.Database.Path, store.Options{Clock: opts.Clock})
	if err != nil {
		return err
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Error("close database", "err", err)
		}
	}()

	if cfg.Database.MigrateOnStart {
		if err := st.Migrate(startCtx); err != nil {
			return err
		}
	}
	var migrated atomic.Bool
	pending, err := st.HasPendingMigrations(startCtx)
	if err != nil {
		return err
	}
	if pending {
		log.Warn("database has pending migrations and migrate_on_start is off; /readyz will report 503")
	} else {
		migrated.Store(true)
	}

	handler := httpapi.New(httpapi.Deps{
		Ready: func(ctx context.Context) error {
			if !migrated.Load() {
				return errors.New("migrations pending")
			}
			return st.Ping(ctx)
		},
		NewID:  opts.NewID,
		Logger: log,
		Web:    web.Handler(web.Dist()),
	})

	ln := opts.Listener
	if ln == nil {
		if ln, err = net.Listen("tcp", cfg.Server.Address); err != nil {
			return fmt.Errorf("listen: %w", err)
		}
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	log.Info("serving", "addr", ln.Addr().String())
	if opts.OnServe != nil {
		opts.OnServe()
	}

	select {
	case err := <-served:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), opts.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}
