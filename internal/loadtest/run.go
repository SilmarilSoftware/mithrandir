// Package loadtest measures Mithrandir against very large synthetic Plex
// libraries. It serves a generated library from fakeplex and a scripted
// model from fakellm, runs the built binary against them as its own
// process, drives it through the HTTP API, and times the API from several
// probes while sync and indexing run, so a slow page or a stuck chat turn
// shows up. Then it times the in-process parts that are hard to reach over
// HTTP: the candidate engine, vector search, a projected TV sync and the
// builtin embedder. It is a tool, not a test: `make loadtest` runs it
// (docs/testing.md, "Load test"), never `go test` or required CI.
package loadtest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

// Embedders the load test can index with.
const (
	// EmbedFake indexes with fakellm's 384-dimension vectors over HTTP: it
	// measures the pipeline and the database, not the model.
	EmbedFake = "fake"
	// EmbedBuiltin indexes with the builtin model, as a real instance does.
	EmbedBuiltin = "builtin"
)

// Options configures one run.
type Options struct {
	// Binary is the mithrandir binary to test, such as bin/mithrandir.
	Binary string
	// Movies and Shows size the generated library (fakeplex.Generate).
	Movies, Shows int
	Seed          uint64
	// Embed is EmbedFake or EmbedBuiltin.
	Embed string
	// ModelDir holds the builtin model's files, for EmbedBuiltin and for
	// the embedder sample.
	ModelDir string
	// EmbedSample is how many documents to embed in-process with the
	// builtin model to measure its speed; zero skips it.
	EmbedSample int
	// Idle is how long to probe the app once indexing is done.
	Idle time.Duration
	// Dir is where the app keeps its database.
	Dir string
	// Log gets progress lines.
	Log io.Writer
	// AppLog, if set, gets the app's own log.
	AppLog io.Writer
	// NoProbes runs the phases with no API probes, to measure the work
	// alone.
	NoProbes bool
	// SecondUser adds a second user of the same Plex server, who signs in
	// once the first is done and runs their own first sync and index.
	SecondUser bool
	// JobHistory is how many finished jobs the first user starts with
	// (seedJobHistory).
	JobHistory int
}

// secondUser is the account the server is shared with for SecondUser.
var secondUser = fakeplex.User{ //nolint:gosec // G101: fake credentials for the fake Plex server
	ID: 2002, UUID: "load-user-0002", Username: "load-friend", Title: "Load Friend",
	AuthToken: "load-friend-token", ServerToken: "load-friend-server-token",
}

// Phase is one stretch of work the app did, with what it cost.
type Phase struct {
	Name string
	Took time.Duration
	// Items is how many items the phase's job handled.
	Items int64
	// CPUCores is the app's average busy cores during the phase.
	CPUCores  float64
	PeakRSSMB float64
	// DBMB is the database and its WAL at the end of the phase.
	DBMB float64
}

// Report is everything one run measured.
type Report struct {
	Movies, Shows, Episodes int
	Embed                   string
	// JobHistory is Options.JobHistory. Reports from before it have none.
	JobHistory int `json:",omitempty"`
	Started    time.Time
	Phases     []Phase
	Probes     []ProbeStats
	Tables     []TableCount
	// SecondUser is what the second user's sync and index added to each
	// table, for a run with one.
	SecondUser   []TableCount `json:",omitempty"`
	Components   []Component
	TV           *TVProjection `json:",omitempty"`
	Builtin      *BuiltinSpeed `json:",omitempty"`
	AppPeakRSSMB float64
	AppCPU       time.Duration
	// HostSpeed is the median of the host speed readings taken before the
	// app starts and after it stops, in MiB a second (host.go). Reports from
	// before it was measured have none.
	HostSpeed float64 `json:",omitempty"`
	Notes     []string
}

func (r *Report) note(format string, args ...any) {
	r.Notes = append(r.Notes, fmt.Sprintf(format, args...))
}

// Run runs the load test once and returns its report. A failure part way
// returns what was measured so far with the error.
func Run(ctx context.Context, o Options) (*Report, error) {
	if o.Log == nil {
		o.Log = io.Discard
	}
	if o.Embed == "" {
		o.Embed = EmbedFake
	}
	rep := &Report{Movies: o.Movies, Shows: o.Shows, Embed: o.Embed, JobHistory: o.JobHistory, Started: time.Now().UTC()}
	logf := func(format string, args ...any) {
		_, _ = fmt.Fprintf(o.Log, "%s "+format+"\n", append([]any{time.Now().Format("15:04:05")}, args...)...)
	}

	logf("generating %d movies and %d shows", o.Movies, o.Shows)
	fx := fakeplex.Generate(fakeplex.GenerateOptions{Movies: o.Movies, Shows: o.Shows, Seed: o.Seed})
	for _, s := range fx.Sections {
		for _, sh := range s.Shows {
			for _, se := range sh.Seasons {
				rep.Episodes += len(se.Episodes)
			}
		}
	}
	if o.SecondUser {
		fx.Members = append(fx.Members, secondUser)
	}
	plexURL, stopPlex, err := serve(ctx, fakeplex.New(fx, fakeplex.Options{AutoAuthorize: true}))
	if err != nil {
		return rep, err
	}
	defer stopPlex()
	llmURL, stopLLM, err := serve(ctx, fakellm.New(script()))
	if err != nil {
		return rep, err
	}
	defer stopLLM()

	// The host's speed, read with the app not yet running and again once it
	// stops, so the readings never slow the phases they judge.
	readings := hostReadings()
	builtinDir := ""
	if o.Embed == EmbedBuiltin {
		builtinDir = o.ModelDir
	}
	a, err := startApp(ctx, o.Binary, o.Dir, plexURL, builtinDir, o.AppLog)
	if err != nil {
		return rep, err
	}
	stopped := false
	defer func() {
		if !stopped {
			a.stop()
		}
	}()
	r := &runner{o: o, rep: rep, app: a, c: newClient(a.url), rec: newRecorder(), logf: logf, llmURL: llmURL, plexURL: plexURL}
	if err := r.setup(ctx); err != nil {
		return rep, fmt.Errorf("setup: %w\napp log:\n%s", err, tail(a.log.String(), 4000))
	}
	if o.JobHistory > 0 {
		logf("seeding %d finished jobs", o.JobHistory)
		// The first sync is done, so its jobs stay the latest.
		if err := seedJobHistory(ctx, a.dbPath, r.userID, r.connectionID, r.libraryID, o.JobHistory, rep.Started); err != nil {
			return rep, err
		}
	}
	runErr := r.journey(ctx)
	rep.Probes = r.rec.stats()
	if ps, err := readProc(a.cmd.Process.Pid); err == nil {
		rep.AppPeakRSSMB, rep.AppCPU = ps.peakMB, ps.cpu
	}
	a.stop()
	stopped = true
	rep.HostSpeed = medianOf(append(readings, hostReadings()...))
	logf("host speed %.0f MiB/s", rep.HostSpeed)
	if runErr != nil {
		return rep, fmt.Errorf("%w\napp log:\n%s", runErr, tail(a.log.String(), 4000))
	}
	if rep.Tables, err = countTables(ctx, a.dbPath); err != nil {
		rep.note("count tables: %v", err)
	}
	if r.firstTables != nil {
		rep.SecondUser = tablesAdded(r.firstTables, rep.Tables)
	}
	logf("timing the candidate engine and vector search in-process")
	if err := r.components(ctx); err != nil {
		return rep, fmt.Errorf("components: %w", err)
	}
	if o.Shows > 0 {
		logf("projecting a TV sync of %d episodes", rep.Episodes)
		if rep.TV, err = r.projectTV(ctx, plexURL); err != nil {
			return rep, fmt.Errorf("tv projection: %w", err)
		}
	}
	if o.EmbedSample > 0 {
		logf("embedding %d documents with the builtin model", o.EmbedSample)
		if rep.Builtin, err = builtinSpeed(ctx, o.ModelDir, a.dbPath, r.userID, r.libraryID, o.EmbedSample); err != nil {
			rep.note("builtin embedder sample skipped: %v", err)
		}
	}
	return rep, nil
}

// runner holds one run's state.
type runner struct {
	o      Options
	rep    *Report
	app    *app
	c      *client
	rec    *recorder
	logf   func(string, ...any)
	llmURL string
	// plexURL is the fake plex.tv, where a second user approves their PIN.
	plexURL string
	// firstTables are the table counts before the second user signed in.
	firstTables []TableCount

	userID, connectionID, libraryID, conversationID string
	chatTurn                                        int

	mu      sync.Mutex
	peakRSS float64 // highest RSS sampled in the current phase
}

// setup signs in as the server owner, connects the server, points every
// model role at fakellm (the embed role only for EmbedFake) and waits for
// the first sync, which records the libraries switched off.
func (r *runner) setup(ctx context.Context) error {
	if err := r.c.signIn(ctx); err != nil {
		return fmt.Errorf("sign in: %w", err)
	}
	var sess struct{ User struct{ ID, Role string } }
	if err := r.c.do(ctx, http.MethodGet, "/api/v1/auth/session", nil, &sess); err != nil {
		return err
	}
	if sess.User.Role != "admin" {
		return fmt.Errorf("signed in as %q, want admin", sess.User.Role)
	}
	r.userID = sess.User.ID
	var servers struct {
		Servers []struct{ MachineIdentifier string }
	}
	if err := r.c.do(ctx, http.MethodGet, "/api/v1/servers", nil, &servers); err != nil {
		return err
	}
	if len(servers.Servers) == 0 {
		return errors.New("no servers listed")
	}
	var conn struct{ ID string }
	if err := r.c.do(ctx, http.MethodPost, "/api/v1/servers/"+servers.Servers[0].MachineIdentifier+"/connect", nil, &conn); err != nil {
		return err
	}
	r.connectionID = conn.ID
	var prov struct{ ID string }
	err := r.c.do(ctx, http.MethodPost, "/api/v1/admin/model-providers", map[string]any{
		"name": "fakellm", "type": "openai_compatible", "baseUrl": r.llmURL + "/v1", "apiKey": "load",
		"capabilities": map[string]any{"tools": true, "jsonSchema": true, "streaming": true, "contextTokens": 32768},
	}, &prov)
	if err != nil {
		return err
	}
	roles := map[string]string{"chat": modelChat, "categorize": modelChat}
	if r.o.Embed == EmbedFake {
		roles["embed"] = modelEmbed
	}
	for role, model := range roles {
		if err := r.c.do(ctx, http.MethodPut, "/api/v1/admin/model-roles/"+role, map[string]string{"providerId": prov.ID, "model": model}, nil); err != nil {
			return err
		}
	}
	for range 600 {
		var libs struct {
			Libraries []struct{ ID, MediaType string }
			Syncs     []struct{ Job job }
		}
		if err := r.c.do(ctx, http.MethodGet, "/api/v1/admin/libraries", nil, &libs); err != nil {
			return err
		}
		for _, l := range libs.Libraries {
			if l.MediaType == "movie" {
				r.libraryID = l.ID
			}
		}
		if r.libraryID != "" && len(libs.Syncs) == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if r.libraryID == "" {
		return errors.New("the first sync recorded no movie library")
	}
	var conv struct{ ID string }
	if err := r.c.do(ctx, http.MethodPost, "/api/v1/libraries/"+r.libraryID+"/conversations", map[string]string{"title": "Load test"}, &conv); err != nil {
		return err
	}
	r.conversationID = conv.ID
	return nil
}

// journey runs the phases with the probes running throughout.
func (r *runner) journey(ctx context.Context) error {
	pctx, stopProbes := context.WithCancel(ctx)
	r.rec.setPhase("sync")
	var probes []probe
	if !r.o.NoProbes {
		probes = r.probes()
	}
	waitProbes := runProbes(pctx, r.rec, probes)
	stopSampler := r.sample(pctx)
	defer func() {
		stopProbes()
		waitProbes()
		stopSampler()
	}()

	// Turning the library on starts the sync that reads it.
	err := r.phase(ctx, "sync", func() (int64, error) {
		if err := r.c.do(ctx, http.MethodPut, "/api/v1/admin/libraries/"+r.libraryID, map[string]bool{"enabled": true}, nil); err != nil {
			return 0, err
		}
		return r.waitSync(ctx)
	})
	if err != nil {
		return err
	}
	if err := r.phase(ctx, "index", func() (int64, error) { return r.waitIndex(ctx, r.c, r.libraryID) }); err != nil {
		return err
	}
	if err := r.phase(ctx, "idle", func() (int64, error) {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(r.o.Idle):
			return 0, nil
		}
	}); err != nil {
		return err
	}
	if err := r.phase(ctx, "categorize", func() (int64, error) {
		var out struct{ Job job }
		if err := r.c.do(ctx, http.MethodPost, "/api/v1/libraries/"+r.libraryID+"/categorize", nil, &out); err != nil {
			return 0, err
		}
		j, err := r.c.waitJob(ctx, out.Job.ID, 250*time.Millisecond, nil)
		return j.ProgressTotal, err
	}); err != nil {
		return err
	}
	// A sync that finds nothing new, as the nightly schedule runs, and the
	// index run after it, which should embed nothing.
	if err := r.phase(ctx, "resync", func() (int64, error) {
		var out struct{ Job job }
		if err := r.c.do(ctx, http.MethodPost, "/api/v1/connections/"+r.connectionID+"/sync", nil, &out); err != nil {
			return 0, err
		}
		j, err := r.c.waitJob(ctx, out.Job.ID, 250*time.Millisecond, nil)
		return j.ProgressDone, err
	}); err != nil {
		return err
	}
	if err := r.phase(ctx, "reindex", func() (int64, error) { return r.waitIndex(ctx, r.c, r.libraryID) }); err != nil {
		return err
	}
	if r.o.SecondUser {
		return r.second(ctx)
	}
	return nil
}

// second runs the first sync and index of a second user of the same
// server, while the probes go on calling the API as the first. The admin
// invites them, they sign in as their own Plex account and connect the
// server, which starts their sync.
func (r *runner) second(ctx context.Context) error {
	var err error
	if r.firstTables, err = countTables(ctx, r.app.dbPath); err != nil {
		return fmt.Errorf("count tables: %w", err)
	}
	var invite struct{ Path string }
	if err := r.c.do(ctx, http.MethodPost, "/api/v1/admin/invitations", nil, &invite); err != nil {
		return err
	}
	_, capability, _ := strings.Cut(invite.Path, "#")
	m := newClient(r.app.url)
	if err := m.signInAs(ctx, r.plexURL, secondUser.UUID, capability); err != nil {
		return fmt.Errorf("sign in the second user: %w", err)
	}
	var servers struct {
		Servers []struct{ MachineIdentifier string }
	}
	if err := m.do(ctx, http.MethodGet, "/api/v1/servers", nil, &servers); err != nil {
		return err
	}
	if len(servers.Servers) == 0 {
		return errors.New("no servers listed for the second user")
	}
	err = r.phase(ctx, "sync (user 2)", func() (int64, error) {
		var conn struct{ ID string }
		if err := m.do(ctx, http.MethodPost, "/api/v1/servers/"+servers.Servers[0].MachineIdentifier+"/connect", nil, &conn); err != nil {
			return 0, err
		}
		// Connecting queued the sync: this returns that job.
		var out struct{ Job job }
		if err := m.do(ctx, http.MethodPost, "/api/v1/connections/"+conn.ID+"/sync", nil, &out); err != nil {
			return 0, err
		}
		return r.waitProgress(ctx, m, out.Job.ID, "sync")
	})
	if err != nil {
		return err
	}
	var libs struct {
		Libraries []struct{ ID, MediaType string }
	}
	if err := m.do(ctx, http.MethodGet, "/api/v1/libraries", nil, &libs); err != nil {
		return err
	}
	library := ""
	for _, l := range libs.Libraries {
		if l.MediaType == "movie" {
			library = l.ID
		}
	}
	if library == "" {
		return errors.New("the second user's sync recorded no movie library")
	}
	return r.phase(ctx, "index (user 2)", func() (int64, error) { return r.waitIndex(ctx, m, library) })
}

// waitProgress waits for a job of c's user, logging its progress every 30
// seconds, and returns the items it handled.
func (r *runner) waitProgress(ctx context.Context, c *client, jobID, name string) (int64, error) {
	last := time.Now()
	j, err := c.waitJob(ctx, jobID, 250*time.Millisecond, func(j job) {
		if time.Since(last) > 30*time.Second {
			r.logf("  %s %d/%d", name, j.ProgressDone, j.ProgressTotal)
			last = time.Now()
		}
	})
	return j.ProgressDone, err
}

// waitSync waits for the connection's running sync and returns the items it
// read.
func (r *runner) waitSync(ctx context.Context) (int64, error) {
	var libs struct {
		Syncs []struct {
			ConnectionID string
			Job          job
		}
	}
	if err := r.c.do(ctx, http.MethodGet, "/api/v1/admin/libraries", nil, &libs); err != nil {
		return 0, err
	}
	for _, s := range libs.Syncs {
		if s.ConnectionID == r.connectionID {
			last := time.Now()
			j, err := r.c.waitJob(ctx, s.Job.ID, 250*time.Millisecond, func(j job) {
				if time.Since(last) > 30*time.Second {
					r.logf("  sync %d/%d", j.ProgressDone, j.ProgressTotal)
					last = time.Now()
				}
			})
			return j.ProgressDone, err
		}
	}
	return 0, errors.New("turning the library on started no sync")
}

// waitIndex waits for the index job of a library of c's user, which a sync
// queues, and returns how many items it embedded.
func (r *runner) waitIndex(ctx context.Context, c *client, libraryID string) (int64, error) {
	for {
		var st struct {
			State string
			Job   *job
		}
		if err := c.do(ctx, http.MethodGet, "/api/v1/libraries/"+libraryID+"/index", nil, &st); err != nil {
			return 0, err
		}
		if st.Job != nil && !st.Job.finished() {
			last := time.Now()
			j, err := c.waitJob(ctx, st.Job.ID, 250*time.Millisecond, func(j job) {
				if time.Since(last) > 30*time.Second {
					r.logf("  index %d/%d", j.ProgressDone, j.ProgressTotal)
					last = time.Now()
				}
			})
			return j.ProgressTotal, err
		}
		if st.State == "ready" {
			return 0, nil // Already done, or nothing to embed.
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// phase times fn as one phase, with the app's CPU and memory over it.
func (r *runner) phase(ctx context.Context, name string, fn func() (int64, error)) error {
	r.logf("phase %s", name)
	before, _ := readProc(r.app.cmd.Process.Pid)
	r.mu.Lock()
	r.peakRSS = before.rssMB
	r.mu.Unlock()
	r.rec.setPhase(name)
	start := time.Now()
	items, err := fn()
	took := time.Since(start)
	after, _ := readProc(r.app.cmd.Process.Pid)
	r.mu.Lock()
	peak := r.peakRSS
	r.mu.Unlock()
	p := Phase{
		Name: name, Took: took, Items: items, PeakRSSMB: peak,
		CPUCores: (after.cpu - before.cpu).Seconds() / took.Seconds(),
		DBMB:     fileMB(r.app.dbPath) + fileMB(r.app.dbPath+"-wal"),
	}
	r.rep.Phases = append(r.rep.Phases, p)
	r.logf("  %s took %s, %d items, %.1f cores, peak %.0f MB, db %.0f MB", name, took.Round(time.Millisecond), items, p.CPUCores, peak, p.DBMB)
	if err != nil {
		return fmt.Errorf("phase %s: %w", name, err)
	}
	return ctx.Err()
}

// sample records the app's highest resident memory in each phase.
func (r *runner) sample(ctx context.Context) (stop func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if ps, err := readProc(r.app.cmd.Process.Pid); err == nil {
				r.mu.Lock()
				r.peakRSS = max(r.peakRSS, ps.rssMB)
				r.mu.Unlock()
			}
		}
	}()
	return func() { <-done }
}

// serve serves h on a loopback port.
func serve(ctx context.Context, h http.Handler) (url string, stop func(), err error) {
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return "http://" + ln.Addr().String(), func() { _ = srv.Close() }, nil
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

// itoa is strconv.Itoa, for query strings.
func itoa(n int) string { return strconv.Itoa(n) }
