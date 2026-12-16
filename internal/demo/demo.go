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
	"slices"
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

// Options pick the demo to start.
type Options struct {
	// Public starts the public demo's fakes: fake Plex approves every PIN
	// as the owner, and its Movies section starts with the collections
	// PublicCollections lists, for the public demo to adopt.
	Public bool
}

// PublicCollections are the collections the public demo's fake Plex starts
// with, made as a person would in Plex before setting Mithrandir up.
var PublicCollections = []fakeplex.Collection{
	{RatingKey: "9001", Title: "Alien Anthology", Items: []string{"119", "120", "121", "122"}},
	{RatingKey: "9002", Title: "Marvel Cinematic Universe", Items: []string{"111", "112", "113", "114", "115", "116", "117", "118"}},
}

// Prompt is a chat question the demo's fake model has a script for.
// Mention, if set, is the title of the managed collection the question
// starts by naming, as @Mention Text.
type Prompt struct {
	Mention, Text string
}

// Prompts are the questions the public demo's chat offers and answers.
var Prompts = []Prompt{
	{Text: "Find me some Christmas movies"},
	{Text: "Make me a playlist for movie night"},
	{Text: "Make a collection of space documentaries"},
	{Mention: "Alien Anthology", Text: "add the prequels and Romulus"},
}

// FilmPrompt is the question a chat about a film starts with, as the web
// app's film page writes it.
const FilmPrompt = "More like this"

// Fakes are the running demo servers.
type Fakes struct {
	// PlexURL serves both plex.tv and the Plex Media Server.
	PlexURL string
	// ServerID is the machine identifier of fake Plex's server.
	ServerID string
	// ModelURL is an OpenAI-compatible base URL.
	ModelURL string
	// PlexAuth is fake Plex's sign-in page, where the person picks a demo
	// account to approve a PIN with. The app serves it on its own origin,
	// since the fakes listen on loopback.
	PlexAuth http.Handler
	servers  []*http.Server
}

// Start serves fakeplex and fakellm on loopback ports chosen by the OS.
func Start(ctx context.Context, opts Options) (*Fakes, error) {
	fx, err := fakeplex.Load(bytes.NewReader(plexJSON))
	if err != nil {
		return nil, fmt.Errorf("demo Plex data: %w", err)
	}
	script, err := fakellm.Load(bytes.NewReader(modelJSON))
	if err != nil {
		return nil, fmt.Errorf("demo model script: %w", err)
	}
	if opts.Public {
		movies := &fx.Sections[0]
		movies.Collections = append(slices.Clone(movies.Collections), PublicCollections...)
	}
	plex := fakeplex.New(fx, fakeplex.Options{AutoAuthorize: opts.Public})
	f := &Fakes{PlexAuth: plex.AuthPage(), ServerID: fx.Server.MachineIdentifier}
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
