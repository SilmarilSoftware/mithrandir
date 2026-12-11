// Package demo runs the owned fakes in-process for demo mode, so the app can
// start with no Plex server, model server or config file.
package demo

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

// The demo data starts as a copy of the test fixtures and may grow apart
// from them.
var (
	//go:embed plex.json
	plexJSON []byte
	//go:embed model.json
	modelJSON []byte
)

// Fakes are the running demo servers.
type Fakes struct {
	// PlexURL serves both plex.tv and the Plex Media Server.
	PlexURL string
	// ModelURL is an OpenAI-compatible base URL.
	ModelURL string
	// PlexAuth is fake Plex's sign-in page, where the person picks a demo
	// account to approve a PIN with. The app serves it on its own origin,
	// since the fakes listen on loopback.
	PlexAuth http.Handler
	servers  []*http.Server
}

// Start serves fakeplex and fakellm on loopback ports chosen by the OS.
func Start(ctx context.Context) (*Fakes, error) {
	fx, err := fakeplex.Load(bytes.NewReader(plexJSON))
	if err != nil {
		return nil, fmt.Errorf("demo Plex data: %w", err)
	}
	script, err := fakellm.Load(bytes.NewReader(modelJSON))
	if err != nil {
		return nil, fmt.Errorf("demo model script: %w", err)
	}
	plex := fakeplex.New(fx, fakeplex.Options{})
	f := &Fakes{PlexAuth: plex.AuthPage()}
	if f.PlexURL, err = f.serve(ctx, plex); err != nil {
		return nil, err
	}
	if f.ModelURL, err = f.serve(ctx, fakellm.New(script)); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func (f *Fakes) serve(ctx context.Context, h http.Handler) (string, error) {
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("demo listen: %w", err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	f.servers = append(f.servers, srv)
	go func() { _ = srv.Serve(ln) }()
	return "http://" + ln.Addr().String(), nil
}

// Close stops the servers.
func (f *Fakes) Close() error {
	var errs []error
	for _, s := range f.servers {
		errs = append(errs, s.Close())
	}
	return errors.Join(errs...)
}
