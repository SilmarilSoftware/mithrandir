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
	servers  []*http.Server
}

// Start serves fakeplex (PINs sign in on first poll) and fakellm on
// loopback ports chosen by the OS.
func Start(_ context.Context) (*Fakes, error) {
	fx, err := fakeplex.Load(bytes.NewReader(plexJSON))
	if err != nil {
		return nil, fmt.Errorf("demo Plex data: %w", err)
	}
	script, err := fakellm.Load(bytes.NewReader(modelJSON))
	if err != nil {
		return nil, fmt.Errorf("demo model script: %w", err)
	}
	f := &Fakes{}
	if f.PlexURL, err = f.serve(fakeplex.New(fx, fakeplex.Options{AutoAuthorize: true})); err != nil {
		return nil, err
	}
	if f.ModelURL, err = f.serve(fakellm.New(script)); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func (f *Fakes) serve(h http.Handler) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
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
