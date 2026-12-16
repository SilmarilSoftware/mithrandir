package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// publicDemo is a running public demo and a visitor's cookies on it.
type publicDemo struct {
	t       *testing.T
	base    string
	serving chan Info
	resets  chan time.Time
	cookies []*http.Cookie
	csrf    string
}

func startPublicDemo(t *testing.T) *publicDemo {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := testConfig(t, true)
	cfg.PublicDemo = true
	var ids atomic.Int64
	d := &publicDemo{t: t, base: "http://" + ln.Addr().String(), serving: make(chan Info, 1), resets: make(chan time.Time)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, cfg, Options{
			Clock:          func() time.Time { return time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC) },
			NewID:          func() string { return fmt.Sprintf("id%d", ids.Add(1)) },
			Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
			Listener:       ln,
			OnServe:        func(i Info) { d.serving <- i },
			DemoResetTicks: d.resets,
		})
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
	d.waitServing()
	return d
}

func (d *publicDemo) waitServing() {
	d.t.Helper()
	select {
	case <-d.serving:
	case <-time.After(30 * time.Second):
		d.t.Fatal("the public demo did not start")
	}
}

// visit signs a new visitor in, as the web app does when it finds no
// session.
func (d *publicDemo) visit() {
	d.t.Helper()
	code, cookies := d.call(http.MethodPost, "/api/v1/auth/demo", nil, nil)
	if code != http.StatusNoContent || len(cookies) == 0 {
		d.t.Fatalf("demo sign-in = %d with cookies %v, want 204 and a session", code, cookies)
	}
	d.cookies = cookies
	var s struct {
		CSRFToken string `json:"csrfToken"`
	}
	if code, _ := d.call(http.MethodGet, "/api/v1/auth/session", nil, &s); code != http.StatusOK {
		d.t.Fatalf("session = %d, want 200", code)
	}
	d.csrf = s.CSRFToken
}

// call sends a same-origin request as the visitor and decodes a JSON
// answer into out, if set.
func (d *publicDemo) call(method, path string, body, out any) (int, []*http.Cookie) {
	d.t.Helper()
	var b io.Reader = http.NoBody
	if body != nil {
		j, _ := json.Marshal(body)
		b = bytes.NewReader(j)
	}
	r, err := http.NewRequest(method, d.base+path, b)
	if err != nil {
		d.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", d.base)
	r.Header.Set("X-CSRF-Token", d.csrf)
	for _, c := range d.cookies {
		r.AddCookie(c)
	}
	resp, err := client.Do(r)
	if err != nil {
		d.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, out); err != nil {
			d.t.Fatalf("decode %s %s: %v", method, path, err)
		}
	}
	if s, ok := out.(*string); ok {
		*s = string(raw)
	}
	return resp.StatusCode, resp.Cookies()
}

type demoProposal struct {
	ID, Title, State string
}

func (d *publicDemo) proposals() []demoProposal {
	d.t.Helper()
	var out struct{ Proposals []demoProposal }
	if code, _ := d.call(http.MethodGet, "/api/v1/proposals", nil, &out); code != http.StatusOK {
		d.t.Fatalf("list proposals = %d", code)
	}
	slices.SortFunc(out.Proposals, func(a, b demoProposal) int { return strings.Compare(a.Title, b.Title) })
	return out.Proposals
}

func TestPublicDemoSignsVisitorsInToASetUpLibrary(t *testing.T) {
	d := startPublicDemo(t)
	d.visit()

	var session struct {
		User struct{ Role string }
		Demo *struct {
			ResetsAt time.Time
			Prompts  []string
		}
	}
	d.call(http.MethodGet, "/api/v1/auth/session", nil, &session)
	if session.User.Role != "admin" || session.Demo == nil {
		t.Fatalf("session = %+v, want the admin on the public demo", session)
	}
	if want := time.Date(2026, 12, 16, 1, 0, 0, 0, time.UTC); !session.Demo.ResetsAt.Equal(want) {
		t.Errorf("resetsAt = %v, want %v", session.Demo.ResetsAt, want)
	}
	if p := session.Demo.Prompts; len(p) != 4 || !strings.HasPrefix(p[3], "@[Alien Anthology](output:") || !strings.HasSuffix(p[3], ") add the prequels and Romulus") {
		t.Errorf("prompts = %q, want four, the last naming the adopted Alien Anthology", p)
	}

	// First look already ran, and what was made in Plex is adopted.
	if got := d.proposals(); len(got) != 2 || got[0].Title != "Harry Potter" || got[1].Title != "The Lord of the Rings" || got[0].State != "staged" {
		t.Errorf("proposals = %+v, want Harry Potter and The Lord of the Rings waiting for review", got)
	}
	var outputs struct{ Outputs []struct{ ID, Title string } }
	d.call(http.MethodGet, "/api/v1/outputs", nil, &outputs)
	var titles []string
	for _, o := range outputs.Outputs {
		titles = append(titles, o.Title)
	}
	slices.Sort(titles)
	if !slices.Equal(titles, []string{"Alien Anthology", "Alien Night", "Marvel Cinematic Universe"}) {
		t.Fatalf("outputs = %q, want what fake Plex started with, adopted", titles)
	}

	// Deleting, signing out and settings get the demo's refusal.
	for _, tt := range []struct{ method, path string }{
		{http.MethodDelete, "/api/v1/outputs/" + outputs.Outputs[0].ID},
		{http.MethodPost, "/api/v1/auth/logout"},
		{http.MethodPut, "/api/v1/admin/sync-settings"},
	} {
		var body string
		if code, _ := d.call(tt.method, tt.path, map[string]any{}, &body); code != http.StatusForbidden || !strings.Contains(body, "demo_mode: ") {
			t.Errorf("%s %s = %d %s, want 403 demo_mode", tt.method, tt.path, code, body)
		}
	}
	if code, _ := d.call(http.MethodPost, "/api/v1/auth/plex/start", map[string]string{"kind": "login"}, nil); code != http.StatusForbidden {
		t.Errorf("Plex sign-in start = %d, want 403: visitors never sign in with Plex", code)
	}
}

func TestPublicDemoStartsAfreshOnEachReset(t *testing.T) {
	d := startPublicDemo(t)
	d.visit()
	hp := d.proposals()[0]
	if code, _ := d.call(http.MethodPost, "/api/v1/proposals/"+hp.ID+"/state", map[string]string{"state": "rejected"}, nil); code != http.StatusOK {
		t.Fatalf("reject = %d, want 200", code)
	}

	d.resets <- time.Time{}
	d.waitServing()

	// The visitor's session went with the old database: the web app signs
	// them in again, to the demo as it started.
	if code, _ := d.call(http.MethodGet, "/api/v1/auth/session", nil, nil); code != http.StatusUnauthorized {
		t.Errorf("old session after the reset = %d, want 401", code)
	}
	d.visit()
	if got := d.proposals(); len(got) != 2 || got[0].State != "staged" {
		t.Errorf("proposals after the reset = %+v, want both waiting again", got)
	}
}

// runPublicDemoWith runs a public demo on opts until it serves, and returns
// what it serves at and a function that stops it and returns Run's error.
func runPublicDemoWith(t *testing.T, cfg config.Config, opts Options) (Info, func() error) {
	t.Helper()
	serving := make(chan Info, 1)
	opts.OnServe = func(i Info) { serving <- i }
	ctx, cancel := context.WithCancel(context.Background())
	done := runPublicDemoOn(ctx, cfg, opts)
	stop := func() error { cancel(); return <-done }
	select {
	case info := <-serving:
		return info, stop
	case err := <-done:
		cancel()
		return Info{}, func() error { return err }
	}
}

// runPublicDemoOn runs a public demo on opts and returns Run's error once
// it stops.
func runPublicDemoOn(ctx context.Context, cfg config.Config, opts Options) <-chan error {
	var ids atomic.Int64
	cfg.PublicDemo = true
	opts.Clock = func() time.Time { return time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC) }
	opts.NewID = func() string { return fmt.Sprintf("id%d", ids.Add(1)) }
	opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg, opts) }()
	return done
}

func TestPublicDemoListensOnItsAddress(t *testing.T) {
	cfg := testConfig(t, true)
	cfg.Server.Address = "127.0.0.1:0"
	info, stop := runPublicDemoWith(t, cfg, Options{})
	resp, err := client.Get("http://" + info.Addr + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("readyz = %d, want 200", resp.StatusCode)
	}
	if err := stop(); err != nil {
		t.Errorf("Run: %v", err)
	}
}

func TestPublicDemoStopsWhenItCannotListen(t *testing.T) {
	cfg := testConfig(t, true)
	cfg.Server.Address = "127.0.0.1:bad"
	_, stop := runPublicDemoWith(t, cfg, Options{})
	if err := stop(); err == nil || !strings.Contains(err.Error(), "listen") {
		t.Errorf("Run = %v, want a listen error", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = ln.Close()
	select {
	case err := <-runPublicDemoOn(context.Background(), testConfig(t, true), Options{Listener: ln}):
		if !errors.Is(err, net.ErrClosed) {
			t.Errorf("Run on a closed listener = %v, want it closed", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run kept going on a closed listener")
	}
}

func TestSeedStopsAtTheFirstStepThatFails(t *testing.T) {
	var took []string
	step := func(name string, err error) seedStep {
		return seedStep{name, func() error { took = append(took, name); return err }}
	}
	err := seed([]seedStep{step("connect", nil), step("sync", errors.New("plex is down")), step("adopt", nil)})
	if err == nil || err.Error() != "public demo sync: plex is down" || !slices.Equal(took, []string{"connect", "sync"}) {
		t.Errorf("seed = %v after %v, want it to stop at sync", err, took)
	}
	if _, err := findLibrary([]store.Library{{Title: "Shorts"}}, "Movies"); err == nil {
		t.Error("findLibrary found Movies among Shorts")
	}
}

func TestServeCutsOffRequestsThatOutlastTheDrain(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	slow := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(entered)
		<-release
	})
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	go func() {
		served <- serve(ctx, slow, ln, events.NewBroker(), Info{}, log, Options{ShutdownTimeout: time.Millisecond})
	}()
	answered := make(chan error, 1)
	go func() {
		resp, err := client.Get("http://" + ln.Addr().String() + "/")
		if err == nil {
			_ = resp.Body.Close()
		}
		answered <- err
	}()
	<-entered
	cancel()
	if err := <-served; !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("serve = %v, want the drain to time out", err)
	}
	if err := <-answered; err == nil {
		t.Error("the slow request got an answer, want its connection closed")
	}
}

func TestAfterTurnStartsAfreshPastASlowDrain(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	slow := fmt.Errorf("shutdown: %w", context.DeadlineExceeded)
	broken := errors.New("database is gone")
	for _, tt := range []struct{ in, want error }{{nil, nil}, {slow, nil}, {broken, broken}} {
		if got := afterTurn(tt.in, log); !errors.Is(got, tt.want) || (got == nil) != (tt.want == nil) {
			t.Errorf("afterTurn(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}
