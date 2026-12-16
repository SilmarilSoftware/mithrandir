package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
			if err := afterTurn(<-done, opts.Logger); err != nil {
				return err
			}
			opts.Logger.Info("public demo starts afresh")
		}
	}
}

// afterTurn is what ends the public demo after a reset stopped its turn
// with err. A request that outlasts the drain does not: serve has closed
// its connection, and the fresh demo starts all the same.
func afterTurn(err error, log *slog.Logger) error {
	if errors.Is(err, context.DeadlineExceeded) {
		log.Warn("public demo: requests outlasted the reset and were cut off", "err", err)
		return nil
	}
	return err
}

// seedPublicDemo sets the public demo up as its owner would: signed in
// through fake Plex, which approves the PIN at once, the server connected,
// Movies on and synced, what was made in Plex adopted, and First look
// asked for. The jobs this queues run here, before the job runner starts,
// so the first visitor finds the demo ready.
func seedPublicDemo(ctx context.Context, s *services, st *store.Store, fakes *demo.Fakes, resetsAt time.Time) (*httpapi.PublicDemo, error) {
	var (
		pending auth.PendingSignIn
		done    *auth.SignedIn
		tn      *store.Tenant
		conn    store.PlexConnection
		libs    []store.Library
		lib     store.Library
		admin   *store.Admin
		list    []store.Adoptable
		adopted = map[string]string{}
	)
	drain := func() error { _, err := s.runner.Drain(ctx); return err }
	err := seed([]seedStep{
		{"sign-in", func() (err error) {
			pending, err = s.signIn.Start(ctx, auth.SignInRequest{Kind: auth.KindLogin})
			return err
		}},
		{"approval", func() (err error) {
			if done, err = s.signIn.Poll(ctx, pending.State, ""); err == nil && done == nil {
				err = errors.New("fake Plex did not approve the PIN")
			}
			return err
		}},
		{"owner", func() (err error) { tn, err = st.Tenant(ctx, done.Session.Session.UserID); return err }},
		// Visitors get sessions of their own, so the sign-in's ends at once.
		{"sign-in session", func() error { return tn.RevokeSession(ctx, done.Session.Session.ID) }},
		{"connect", func() (err error) { conn, err = s.conns.Connect(ctx, tn, fakes.ServerID); return err }},
		{"sync", func() error { _, _, err := s.catalog.StartSync(ctx, tn, conn.ID); return err }},
		{"sync jobs", drain},
		{"libraries", func() (err error) { libs, err = tn.Libraries(ctx); return err }},
		{"library", func() (err error) { lib, err = findLibrary(libs, publicDemoLibrary); return err }},
		{"admin", func() (err error) { admin, err = tn.Admin(ctx); return err }},
		{"turn on", func() error { return admin.SetLibraryEnabled(ctx, lib.ID, true) }},
		{"library sync", func() error { _, _, err := s.catalog.StartSyncForLibraryOn(ctx, tn, conn.ID); return err }},
		{"library sync jobs", drain},
		{"adoptable", func() (err error) { list, err = tn.AdoptableOutputs(ctx, lib.ID, true); return err }},
		{"adopt", func() error {
			for _, a := range list {
				o, err := s.outputs.Adopt(ctx, tn, lib.ID, a.Kind, a.RatingKey)
				if err != nil {
					return fmt.Errorf("%q: %w", a.Title, err)
				}
				adopted[o.Title] = o.ID
			}
			return nil
		}},
		{"first look", func() error { _, _, err := s.categorizer.Start(ctx, tn, lib.ID); return err }},
		{"first look jobs", drain},
	})
	if err != nil {
		return nil, err
	}
	return &httpapi.PublicDemo{OwnerID: tn.UserID(), ResetsAt: resetsAt, Prompts: demoPrompts(adopted), FilmPrompt: demo.FilmPrompt}, nil
}

// seedStep is one thing the public demo's owner does to set it up.
type seedStep struct {
	name string
	do   func() error
}

// seed takes steps in order, and stops at the first that fails.
func seed(steps []seedStep) error {
	for _, s := range steps {
		if err := s.do(); err != nil {
			return fmt.Errorf("public demo %s: %w", s.name, err)
		}
	}
	return nil
}

// findLibrary is the library with title.
func findLibrary(libs []store.Library, title string) (store.Library, error) {
	for _, l := range libs {
		if l.Title == title {
			return l, nil
		}
	}
	return store.Library{}, fmt.Errorf("fake Plex has no %s library", title)
}

// demoPrompts are the chat messages the demo offers, as the composer sends
// them: a mention of a managed collection is written with its ID.
func demoPrompts(outputs map[string]string) []string {
	out := make([]string, 0, len(demo.Prompts))
	for _, p := range demo.Prompts {
		if p.Mention == "" {
			out = append(out, p.Text)
			continue
		}
		if id, ok := outputs[p.Mention]; ok {
			out = append(out, fmt.Sprintf("@[%s](output:%s) %s", p.Mention, id, p.Text))
		}
	}
	return out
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
