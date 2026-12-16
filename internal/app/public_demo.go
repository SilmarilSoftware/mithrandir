package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/demo"
	"github.com/SilmarilSoftware/mithrandir/internal/httpapi"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// publicDemoEvery is how long the public demo runs before it starts afresh.
const publicDemoEvery = time.Hour

// publicDemoLibrary is the library the public demo turns on.
const publicDemoLibrary = "Movies"

// runPublicDemo serves the public demo and starts it afresh, with a new
// database and new fakes, on each tick of opts.DemoResetTicks: hourly
// unless a test injects them. Connections that arrive while it restarts
// wait for the fresh one.
func runPublicDemo(ctx context.Context, cfg config.Config, opts Options) error {
	ln := opts.Listener
	if ln == nil {
		var err error
		if ln, err = new(net.ListenConfig).Listen(ctx, "tcp", cfg.Server.Address); err != nil {
			return fmt.Errorf("listen: %w", err)
		}
	}
	h := newHandoff(ln)
	defer h.close()
	ticks := opts.DemoResetTicks
	if ticks == nil {
		t := time.NewTicker(publicDemoEvery)
		defer t.Stop()
		ticks = t.C
	}
	for {
		turnCtx, stop := context.WithCancel(ctx)
		o := opts
		o.Listener = h.turn()
		done := make(chan error, 1)
		go func() { done <- run(turnCtx, cfg, o, opts.Clock().Add(publicDemoEvery)) }()
		select {
		case err := <-done:
			stop()
			return err
		case <-ctx.Done():
			stop()
			return <-done
		case <-ticks:
			stop()
			if err := <-done; err != nil {
				return err
			}
			opts.Logger.Info("public demo starts afresh")
		}
	}
}

// seedPublicDemo sets the public demo up as its owner would: signed in
// through fake Plex, which approves the PIN at once, the server connected,
// Movies on and synced, what was made in Plex adopted, and First look
// asked for. The jobs this queues run here, before the job runner starts,
// so the first visitor finds the demo ready.
func seedPublicDemo(ctx context.Context, s *services, st *store.Store, fakes *demo.Fakes, resetsAt time.Time) (*httpapi.PublicDemo, error) {
	tn, err := signInDemoOwner(ctx, s, st)
	if err != nil {
		return nil, err
	}
	conn, err := s.conns.Connect(ctx, tn, fakes.ServerID)
	if err != nil {
		return nil, fmt.Errorf("public demo connect: %w", err)
	}
	if err := runJobs(ctx, s, func() error { _, _, err := s.catalog.StartSync(ctx, tn, conn.ID); return err }); err != nil {
		return nil, err
	}
	lib, err := demoLibrary(ctx, tn)
	if err != nil {
		return nil, err
	}
	admin, err := tn.Admin(ctx)
	if err != nil {
		return nil, fmt.Errorf("public demo admin: %w", err)
	}
	if err := admin.SetLibraryEnabled(ctx, lib.ID, true); err != nil {
		return nil, fmt.Errorf("public demo library: %w", err)
	}
	if err := runJobs(ctx, s, func() error { _, _, err := s.catalog.StartSyncForLibraryOn(ctx, tn, conn.ID); return err }); err != nil {
		return nil, err
	}
	adopted, err := adoptAll(ctx, s, tn, lib.ID)
	if err != nil {
		return nil, err
	}
	if err := runJobs(ctx, s, func() error { _, _, err := s.categorizer.Start(ctx, tn, lib.ID); return err }); err != nil {
		return nil, err
	}
	return &httpapi.PublicDemo{OwnerID: tn.UserID(), ResetsAt: resetsAt, Prompts: demoPrompts(adopted)}, nil
}

// signInDemoOwner signs fake Plex's owner in, the first sign-in, which
// makes them admin. Visitors get sessions of their own, so the sign-in's
// session ends at once.
func signInDemoOwner(ctx context.Context, s *services, st *store.Store) (*store.Tenant, error) {
	pending, err := s.signIn.Start(ctx, auth.SignInRequest{Kind: auth.KindLogin})
	if err != nil {
		return nil, fmt.Errorf("public demo sign-in: %w", err)
	}
	done, err := s.signIn.Poll(ctx, pending.State, "")
	if err == nil && done == nil {
		err = errors.New("fake Plex did not approve the PIN")
	}
	if err != nil {
		return nil, fmt.Errorf("public demo sign-in: %w", err)
	}
	tn, err := st.Tenant(ctx, done.Session.Session.UserID)
	if err != nil {
		return nil, fmt.Errorf("public demo owner: %w", err)
	}
	if err := tn.RevokeSession(ctx, done.Session.Session.ID); err != nil {
		return nil, fmt.Errorf("public demo sign-in: %w", err)
	}
	return tn, nil
}

// runJobs queues jobs with queue, then runs them and every job they queue
// in turn.
func runJobs(ctx context.Context, s *services, queue func() error) error {
	if err := queue(); err != nil {
		return fmt.Errorf("public demo: %w", err)
	}
	if _, err := s.runner.Drain(ctx); err != nil {
		return fmt.Errorf("public demo jobs: %w", err)
	}
	return nil
}

// demoLibrary is the library the public demo turns on.
func demoLibrary(ctx context.Context, tn *store.Tenant) (store.Library, error) {
	libs, err := tn.Libraries(ctx)
	if err != nil {
		return store.Library{}, fmt.Errorf("public demo libraries: %w", err)
	}
	for _, l := range libs {
		if l.Title == publicDemoLibrary {
			return l, nil
		}
	}
	return store.Library{}, fmt.Errorf("public demo: fake Plex has no %s library", publicDemoLibrary)
}

// adoptAll adopts every collection and playlist made in Plex in the
// library, and returns the managed outputs by title.
func adoptAll(ctx context.Context, s *services, tn *store.Tenant, libraryID string) (map[string]string, error) {
	list, err := tn.AdoptableOutputs(ctx, libraryID, true)
	if err != nil {
		return nil, fmt.Errorf("public demo adoptable: %w", err)
	}
	ids := map[string]string{}
	for _, a := range list {
		o, err := s.outputs.Adopt(ctx, tn, libraryID, a.Kind, a.RatingKey)
		if err != nil {
			return nil, fmt.Errorf("public demo adopt %q: %w", a.Title, err)
		}
		ids[o.Title] = o.ID
	}
	return ids, nil
}

// demoPrompts are the chat messages the demo answers, as the composer sends
// them: a mention of a managed collection is written with its ID.
func demoPrompts(outputs map[string]string) []string {
	out := make([]string, 0, len(demo.Prompts)+1)
	for _, p := range demo.Prompts {
		if p.Mention == "" {
			out = append(out, p.Text)
			continue
		}
		if id, ok := outputs[p.Mention]; ok {
			out = append(out, fmt.Sprintf("@[%s](output:%s) %s", p.Mention, id, p.Text))
		}
	}
	return append(out, demo.FilmPrompt.Text)
}

// handoff accepts connections on one listener for servers that serve one
// after another: each turn's server takes those that arrive while it
// serves, and those that arrive between two turns wait for the next.
type handoff struct {
	ln    net.Listener
	conns chan net.Conn
	// failed closes when ln stops accepting, after err is set.
	failed chan struct{}
	err    error
	quit   chan struct{}
	once   sync.Once
}

func newHandoff(ln net.Listener) *handoff {
	h := &handoff{ln: ln, conns: make(chan net.Conn), failed: make(chan struct{}), quit: make(chan struct{})}
	go h.accept()
	return h
}

func (h *handoff) accept() {
	defer close(h.failed)
	for {
		c, err := h.ln.Accept()
		if err != nil {
			h.err = err
			return
		}
		h.pass(c)
	}
}

// pass waits for a turn to take c, or closes it once the handoff closes.
func (h *handoff) pass(c net.Conn) {
	select {
	case h.conns <- c:
	case <-h.quit:
		_ = c.Close()
	}
}

// close stops accepting.
func (h *handoff) close() {
	h.once.Do(func() { close(h.quit) })
	_ = h.ln.Close()
}

// turn is a listener for the next server. Closing it leaves the handoff
// accepting.
func (h *handoff) turn() net.Listener {
	return &turnListener{h: h, closed: make(chan struct{})}
}

type turnListener struct {
	h      *handoff
	closed chan struct{}
	once   sync.Once
}

func (t *turnListener) Accept() (net.Conn, error) {
	select {
	case c := <-t.h.conns:
		select {
		case <-t.closed:
			// The server is shutting down: the next turn takes it.
			go t.h.pass(c)
			return nil, net.ErrClosed
		default:
			return c, nil
		}
	case <-t.closed:
		return nil, net.ErrClosed
	case <-t.h.failed:
		return nil, t.h.err
	}
}

func (t *turnListener) Close() error {
	t.once.Do(func() { close(t.closed) })
	return nil
}

func (t *turnListener) Addr() net.Addr { return t.h.ln.Addr() }
