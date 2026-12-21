// Package app wires the packages together and owns startup and shutdown.
package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/demo"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/httpapi"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/mcpserver"
	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/telemetry"
	"github.com/SilmarilSoftware/mithrandir/internal/version"
	"github.com/SilmarilSoftware/mithrandir/internal/web"
)

// Options carries the app's injected dependencies. Zero values get
// production defaults.
type Options struct {
	Clock  func() time.Time
	NewID  func() string
	Logger *slog.Logger
	// Random supplies tokens, nonces and the demo deployment key. Nil means
	// crypto/rand.Reader.
	Random io.Reader
	// Listener, if set, is used instead of listening on the configured address.
	Listener net.Listener
	// ShutdownTimeout bounds draining in-flight requests. Zero means 10s.
	ShutdownTimeout time.Duration
	// OnServe, if set, is called once the server accepts connections.
	OnServe func(Info)
	// PruneTicks, if set, replaces the hourly ticker that deletes stale
	// sign-ins, sessions and invitations.
	PruneTicks <-chan time.Time
	// SyncTicks, if set, replaces the once-a-minute ticker on which the sync
	// schedule looks for connections due a sync.
	SyncTicks <-chan time.Time
	// VectorTicks, if set, replaces the once-a-minute ticker on which chat
	// drops the library vectors no search has used for ten minutes.
	VectorTicks <-chan time.Time
	// DemoResetTicks, if set, replaces the hourly ticker on which the public
	// demo starts afresh.
	DemoResetTicks <-chan time.Time
}

// Info describes the running app.
type Info struct {
	Addr string
	// PlexURL and ModelURL are the in-process fakes in demo mode, else "".
	PlexURL  string
	ModelURL string
	// Unclaimed reports that nobody had set up the instance at startup: the
	// first Plex server owner to sign in becomes the admin.
	Unclaimed bool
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
	if o.Random == nil {
		o.Random = rand.Reader
	}
	if o.ShutdownTimeout == 0 {
		o.ShutdownTimeout = 10 * time.Second
	}
}

// newSealer is demo mode's sealer: the configured deployment key, or a
// random key that lasts until the process exits.
func newSealer(cfg config.Config, random io.Reader) (*seal.Sealer, error) {
	if cfg.DeploymentKey != "" {
		return seal.ParseKey(cfg.DeploymentKey.Reveal(), random)
	}
	if !cfg.Demo {
		return nil, errors.New("deployment_key is required unless demo mode is on")
	}
	key := make([]byte, seal.KeySize)
	defer clear(key)
	if _, err := io.ReadFull(random, key); err != nil {
		return nil, fmt.Errorf("demo deployment key: %w", err)
	}
	return seal.New(key, random)
}

// startJobs requeues jobs a previous process left running, then runs the
// queue in the background until ctx is done or the returned function is
// called. That function stops the runner and waits for it, so the database
// is not closed under a running job, whichever way Run returns.
func startJobs(ctx context.Context, runner *jobs.Runner) (func(), error) {
	if _, err := runner.Recover(context.WithoutCancel(ctx)); err != nil {
		return nil, err
	}
	jobsCtx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() { runner.Run(jobsCtx); close(stopped) }()
	return func() { cancel(); <-stopped }, nil
}

// startPruning deletes stale sign-ins, sessions and invitations, and usage
// history past its retention, now, then on each tick until ctx is done or
// the returned function is called, which waits for a prune in progress. A
// nil ticks prunes hourly.
func startPruning(ctx context.Context, st *store.Store, log *slog.Logger, ticks <-chan time.Time) (func(), error) {
	prune := func(ctx context.Context) error {
		n, err := st.PruneAuth(ctx)
		if err != nil {
			return err
		}
		if n > 0 {
			log.InfoContext(ctx, "deleted stale sign-ins, sessions and invitations", "rows", n)
		}
		n, err = st.PruneUsage(ctx)
		if err == nil && n > 0 {
			log.InfoContext(ctx, "deleted usage history past its retention", "rows", n)
		}
		return err
	}
	if err := prune(context.WithoutCancel(ctx)); err != nil {
		return nil, err
	}
	return every(ctx, time.Hour, ticks, func(ctx context.Context) {
		if err := prune(ctx); err != nil && ctx.Err() == nil {
			log.ErrorContext(ctx, "delete stale rows", "err", err)
		}
	}), nil
}

// startSyncSchedule runs the sync schedule on each tick until ctx is done or
// the returned function is called, which waits for a tick in progress. A nil
// ticks looks once a minute.
func startSyncSchedule(ctx context.Context, sched *catalog.Schedule, ticks <-chan time.Time) func() {
	return every(ctx, time.Minute, ticks, func(ctx context.Context) {
		if _, err := sched.Tick(ctx); err != nil && ctx.Err() == nil {
			sched.Logger.ErrorContext(ctx, "sync schedule", "err", err)
		}
	})
}

// startVectorSweep drops idle chat vectors on each tick until ctx is done
// or the returned function is called. A nil ticks sweeps once a minute.
func startVectorSweep(ctx context.Context, vectors *chat.Vectors, ticks <-chan time.Time) func() {
	return every(ctx, time.Minute, ticks, func(context.Context) { vectors.Sweep() })
}

// startRecounts queues the categorize recounts that status requests ask
// for, in the background, until ctx is done or the returned function is
// called, which waits for one in progress.
func startRecounts(ctx context.Context, c *categorize.Service, log *slog.Logger) func() {
	ctx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		c.RunRecounts(ctx, func(err error) { log.ErrorContext(ctx, "queue categorize recount", "err", err) })
	}()
	return func() { cancel(); <-stopped }
}

// every calls fn on each tick in the background until ctx is done or the
// returned function is called, which waits for a call in progress. A nil
// ticks ticks every interval.
func every(ctx context.Context, interval time.Duration, ticks <-chan time.Time, fn func(context.Context)) func() {
	stop := func() {}
	if ticks == nil {
		t := time.NewTicker(interval)
		ticks, stop = t.C, t.Stop
	}
	ctx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticks:
				fn(ctx)
			}
		}
	}()
	return func() { cancel(); <-stopped; stop() }
}

// serverFor is the HTTP server for handler. There is no ReadTimeout or
// WriteTimeout: either would cut off the event stream. The API bounds
// reading request bodies itself.
func serverFor(handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
}

// plexSignIn returns the Plex PIN sign-in, talking to plex.tv, or to the
// demo fake when demoPlexURL is set. Once the database is migrated it makes
// sure the instance has its stable Plex client identifier.
func plexSignIn(ctx context.Context, st *store.Store, migrated bool, demoPlexURL string, sessions *auth.Sessions, opts Options) (*auth.PlexSignIn, error) {
	id := plex.Identity{Product: "Mithrandir", Version: version.Version, Platform: "Mithrandir", Device: "Mithrandir server"}
	if migrated {
		settings, err := st.AppSettings(ctx)
		if errors.Is(err, store.ErrNotFound) {
			settings.PlexClientIdentifier = opts.NewID()
			err = st.SaveAppSettings(ctx, settings)
		}
		if err != nil {
			return nil, fmt.Errorf("plex client identifier: %w", err)
		}
		id.ClientIdentifier = settings.PlexClientIdentifier
	}
	tvURL := plex.DefaultTVURL
	if demoPlexURL != "" {
		tvURL = demoPlexURL
	}
	tv, err := plex.NewTVClient(tvURL, id, nil)
	if err != nil {
		return nil, err
	}
	return &auth.PlexSignIn{
		Store: st, Sealer: sessions.Sealer, Sessions: sessions, TV: tv, Identity: id,
		Clock: opts.Clock, NewID: opts.NewID, Random: opts.Random,
	}, nil
}

// randomID returns 16 random bytes as hex.
func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Run opens the store, migrates it when configured, and serves HTTP until
// ctx is done. Then it stops accepting connections, drains in-flight
// requests and closes the database. The public demo does that afresh every
// hour.
func Run(ctx context.Context, cfg config.Config, opts Options) error {
	opts.defaults()
	if cfg.PublicDemo {
		return runPublicDemo(ctx, cfg, opts)
	}
	return run(ctx, cfg, opts, time.Time{})
}

// run is Run once. On the public demo, demoResetsAt is when this run ends.
func run(ctx context.Context, cfg config.Config, opts Options, demoResetsAt time.Time) error {
	// Startup runs to completion even if a signal arrives, so a migration is
	// never cut off halfway; shutdown starts once the server is up.
	startCtx := context.WithoutCancel(ctx)
	tel, err := telemetry.New(startCtx, telemetry.Options{Endpoint: cfg.OTel.ExporterOTLPEndpoint, Version: version.Version})
	if err != nil {
		return err
	}
	// Deferred first, so it flushes after everything else has stopped.
	defer func() {
		if err := tel.Shutdown(ctx); err != nil {
			opts.Logger.Warn("flush telemetry", "err", err)
		}
	}()
	log := tel.Logger(opts.Logger)
	if tel != nil {
		log.Info("OTLP export on")
	}

	var info Info
	demoFakes, stopDemo, err := startDemo(startCtx, &cfg, &info, log)
	if err != nil {
		return err
	}
	defer stopDemo()
	for _, w := range cfg.Warnings() {
		log.Warn(w)
	}
	st, migrated, err := openStore(startCtx, cfg, opts.Clock, log)
	if err != nil {
		return err
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Error("close database", "err", err)
		}
	}()
	sealer, err := deploymentSealer(startCtx, cfg, st, migrated, opts.Random, log)
	if err != nil {
		return err
	}
	// The demo's model settings are fixed to its bundled fake model, so a
	// visitor cannot point the instance's model calls anywhere else.
	var demoModelBaseURL string
	if demoFakes != nil {
		demoModelBaseURL = info.ModelURL + "/v1"
	}
	if migrated {
		if err := seedModels(startCtx, st, cfg.Models.BuiltinDir, demoModelBaseURL, opts.NewID(), log); err != nil {
			return err
		}
	}

	w := wiring{cfg: cfg, st: st, sealer: sealer, migrated: migrated, demo: demoFakes, demoModelBaseURL: demoModelBaseURL, log: log, opts: opts}
	if tel != nil {
		w.tracer = tel.Tracer()
	}
	s, err := w.services(startCtx, info.PlexURL, tel)
	if err != nil {
		return err
	}
	if migrated && cfg.PublicDemo {
		if w.publicDemo, err = seedPublicDemo(startCtx, s, st, demoFakes, demoResetsAt); err != nil {
			return err
		}
	}
	if migrated {
		stop, err := s.startBackground(ctx, w)
		if err != nil {
			return err
		}
		defer stop()
	}
	handler, err := w.handler(startCtx, s)
	if err != nil {
		return err
	}

	ln := opts.Listener
	if ln == nil {
		if ln, err = new(net.ListenConfig).Listen(startCtx, "tcp", cfg.Server.Address); err != nil {
			return fmt.Errorf("listen: %w", err)
		}
	}
	info.Addr = ln.Addr().String()
	if migrated {
		if info.Unclaimed, err = unclaimed(startCtx, st, cfg, log); err != nil {
			_ = ln.Close()
			return err
		}
	}
	return serve(ctx, handler, ln, s.broker, info, log, opts)
}

// startDemo starts demo mode's in-process fakes when cfg asks for it,
// records their addresses in info and moves a default database to a
// temporary directory. The returned function stops them and removes it.
func startDemo(ctx context.Context, cfg *config.Config, info *Info, log *slog.Logger) (*demo.Fakes, func(), error) {
	if !cfg.Demo {
		return nil, func() {}, nil
	}
	fakes, err := demo.Start(ctx, demo.Options{Public: cfg.PublicDemo})
	if err != nil {
		return nil, nil, err
	}
	stop := func() { _ = fakes.Close() }
	info.PlexURL, info.ModelURL = fakes.PlexURL, fakes.ModelURL
	// The public demo starts with an empty database every time.
	if cfg.Database.Path == config.Defaults().Database.Path || cfg.PublicDemo {
		dir, err := os.MkdirTemp("", "mithrandir-demo-")
		if err != nil {
			stop()
			return nil, nil, fmt.Errorf("demo database: %w", err)
		}
		stop = func() { _ = fakes.Close(); _ = os.RemoveAll(dir) }
		cfg.Database.Path = filepath.Join(dir, "mithrandir.db")
	}
	log.Info("demo mode", "plex_url", info.PlexURL, "model_url", info.ModelURL, "database", cfg.Database.Path)
	return fakes, stop, nil
}

// openStore opens the database, migrating it when cfg says to, and reports
// whether it is fully migrated. Until it is, /readyz reports 503 and nothing
// reads or writes app data.
func openStore(ctx context.Context, cfg config.Config, clock func() time.Time, log *slog.Logger) (*store.Store, bool, error) {
	if !cfg.Demo {
		if err := checkDataDir(filepath.Dir(cfg.Database.Path)); err != nil {
			return nil, false, err
		}
	}
	st, err := store.Open(ctx, cfg.Database.Path, store.Options{Clock: clock})
	if err != nil {
		return nil, false, err
	}
	migrated, err := migrate(ctx, st, cfg.Database.MigrateOnStart)
	if err != nil {
		_ = st.Close()
		return nil, false, err
	}
	if !migrated {
		log.Warn("database has pending migrations and migrate_on_start is off; /readyz will report 503")
	}
	return st, migrated, nil
}

// migrate runs the migrations when onStart is set, and reports whether none
// is pending.
func migrate(ctx context.Context, st *store.Store, onStart bool) (bool, error) {
	if onStart {
		if err := st.Migrate(ctx); err != nil {
			return false, err
		}
	}
	pending, err := st.HasPendingMigrations(ctx)
	return !pending, err
}

// seedModels points every model role at the demo's fake model when
// demoModelBaseURL is set, and otherwise picks the builtin embedder for
// Embed while nothing is picked.
func seedModels(ctx context.Context, st *store.Store, builtinDir, demoModelBaseURL, id string, log *slog.Logger) error {
	if demoModelBaseURL != "" {
		return seedDemoModels(ctx, st, demoModelBaseURL, id)
	}
	return seedBuiltinEmbed(ctx, st, builtinDir, id, log)
}

// wiring is what Run builds the services from.
type wiring struct {
	cfg              config.Config
	st               *store.Store
	sealer           *seal.Sealer
	migrated         bool
	demo             *demo.Fakes
	demoModelBaseURL string
	// publicDemo is set on the public demo once it is set up.
	publicDemo *httpapi.PublicDemo
	tracer     trace.Tracer
	log        *slog.Logger
	opts       Options
}

// services are the app's long-lived parts, wired together.
type services struct {
	broker          *events.Broker
	sessions        *auth.Sessions
	agentTokens     *auth.AgentTokens
	signIn          *auth.PlexSignIn
	addresses       *auth.Addresses
	conns           *connections.Service
	newPMS          func(baseURL, token string) (*plex.PMSClient, error)
	metrics         *metrics.Metrics
	metricsSettings store.MetricsSettings
	runner          *jobs.Runner
	ai              *ai.Settings
	categorizer     *categorize.Service
	vectors         *chat.Vectors
	chats           *chat.Service
	indexer         *index.Service
	outputs         *outputs.Service
	catalog         *catalog.Service
	// syncInterval reads the scheduled sync interval; nil turns the schedule off.
	syncInterval func(context.Context) (time.Duration, error)
}

// services builds the services and registers every job type. plexURL is
// demo mode's fake Plex, or "".
func (w wiring) services(ctx context.Context, plexURL string, tel *telemetry.Telemetry) (*services, error) {
	s := &services{broker: events.NewBroker()}
	if err := w.signIn(ctx, s, plexURL); err != nil {
		return nil, err
	}
	pmsHTTP := plex.NewGuardedHTTPClient(plexGuard(w.cfg))
	if w.tracer != nil {
		pmsHTTP.Transport = telemetry.Transport(pmsHTTP.Transport, w.tracer, "plex")
	}
	identity := s.signIn.Identity
	s.newPMS = func(baseURL, token string) (*plex.PMSClient, error) {
		return plex.NewPMSClient(baseURL, token, identity, pmsHTTP)
	}
	s.conns = &connections.Service{TV: s.signIn.TV, Sealer: w.sealer, Clock: w.opts.Clock, NewID: w.opts.NewID, NewPMS: s.newPMS}
	// Metrics are always recorded: an admin can turn /metrics on in
	// Settings > Monitoring at any time, and OTLP export reads them too.
	s.metrics = metrics.New(version.Version, metrics.Gauges{JobsQueued: w.st.QueuedJobs, IndexItems: w.st.IndexItems}, w.log)
	if err := tel.ExportMetrics(ctx, s.metrics.Gatherer()); err != nil {
		return nil, err
	}
	// Until the migrations run, /metrics stays off.
	if w.migrated {
		var err error
		if s.metricsSettings, err = w.st.MetricsSettings(ctx); err != nil {
			return nil, err
		}
	}
	w.jobServices(s)
	return s, nil
}

// signIn builds the sessions, the Plex PIN sign-in and the instance
// addresses. plexURL is demo mode's fake Plex, or "".
func (w wiring) signIn(ctx context.Context, s *services, plexURL string) error {
	s.sessions = &auth.Sessions{Store: w.st, Sealer: w.sealer, Clock: w.opts.Clock, NewID: w.opts.NewID, Random: w.opts.Random}
	s.agentTokens = &auth.AgentTokens{Store: w.st, Clock: w.opts.Clock, Random: w.opts.Random}
	tvURL := plexURL
	if u := w.cfg.TestPlexTVURL(); u != "" && w.demo == nil {
		tvURL = u
	}
	signIn, err := plexSignIn(ctx, w.st, w.migrated, tvURL, s.sessions, w.opts)
	if err != nil {
		return err
	}
	if tvURL != plexURL {
		// The fake plex.tv approves PINs itself; its auth page stays on loopback.
		signIn.AuthURL = strings.TrimRight(tvURL, "/") + "/auth"
	}
	// Demo mode never pins its address: any visitor is its admin, and it
	// keeps accepting an Origin that matches the request's own host.
	loadAddresses := w.st.InstanceAddresses
	if w.cfg.Demo {
		loadAddresses = nil
	}
	s.addresses = auth.NewAddresses(auth.Origin(w.cfg.Server.PublicURL), loadAddresses, w.log)
	if w.migrated {
		if err := s.addresses.Refresh(ctx); err != nil {
			return fmt.Errorf("read instance addresses: %w", err)
		}
	}
	signIn.Addresses = s.addresses
	// A configured public URL already pins the origin, and a demo has no
	// address to protect, so either may be set up from any name.
	signIn.ClaimFromAnyHost = w.cfg.Demo || w.cfg.Server.PublicURL != ""
	if w.demo != nil {
		signIn.AuthURL = httpapi.DemoPlexAuthPath
	}
	s.signIn = signIn
	return nil
}

// jobServices builds the job runner and the services that run as jobs, and
// registers each job type.
func (w wiring) jobServices(s *services) {
	opts, st := w.opts, w.st
	s.runner = jobs.New(st, jobs.Options{Logger: w.log, Events: s.broker, Observe: s.metrics.ObserveJob, Clock: opts.Clock, Tracer: w.tracer})
	s.ai = &ai.Settings{Sealer: w.sealer, NewID: opts.NewID, Usage: st, Observe: s.metrics.ObserveAI, Tracer: w.tracer, Clock: opts.Clock, Logger: w.log, BuiltinModelDir: w.cfg.Models.BuiltinDir, FixedBaseURL: w.demoModelBaseURL}
	roleModel := func(role string) func(context.Context) (ai.Model, error) {
		return func(ctx context.Context) (ai.Model, error) { return s.ai.RoleModel(ctx, role) }
	}
	s.categorizer = &categorize.Service{Store: st, Wake: s.runner.Wake, Model: roleModel(ai.ModelRoleCategorize), Quote: func(ctx context.Context) (ai.RoleQuote, error) {
		return s.ai.RoleQuote(ctx, ai.ModelRoleCategorize)
	}}
	s.runner.Register(categorize.JobType, s.categorizer.Run)
	s.runner.Register(categorize.SummaryJobType, s.categorizer.Summarize)
	s.vectors = &chat.Vectors{Clock: opts.Clock}
	s.chats = &chat.Service{
		Store: st, Wake: s.runner.Wake, Events: s.broker, Logger: w.log, Embed: s.ai.RoleEmbedModel, Vectors: s.vectors,
		Model: roleModel(ai.ModelRoleChat),
		PickedModel: func(ctx context.Context, pick store.ChatPick) (ai.Model, error) {
			p, err := st.OfferedChatProvider(ctx, pick.ProviderID, pick.Model)
			if err != nil {
				return nil, err
			}
			return s.ai.ProviderModel(ctx, p, pick.Model, ai.ModelRoleChat)
		},
	}
	s.runner.Register(chat.JobType, s.chats.Run)
	s.indexer = &index.Service{Store: st, Wake: s.runner.Wake, Embedder: s.ai.RoleEmbedModel, AfterIndex: s.categorizer.AfterIndex, Clock: opts.Clock}
	s.runner.Register(index.JobType, s.indexer.Run)
	s.outputs = &outputs.Service{
		Store: st, Sealer: w.sealer, Connections: s.conns, NewPMS: s.newPMS, Wake: s.runner.Wake,
		Publish: s.broker.Publish, Logger: w.log, Model: roleModel(ai.ModelRoleCategorize),
	}
	s.runner.Register(outputs.ApplyJobType, s.outputs.Apply)
	s.runner.Register(outputs.ReconcileJobType, s.outputs.Reconcile)
	s.runner.Register(outputs.UpdateJobType, s.outputs.Update)
	s.runner.Register(outputs.DeleteJobType, s.outputs.Delete)
	s.runner.Register(outputs.ResyncJobType, s.outputs.Resync)
	s.runner.Register(outputs.PullJobType, s.outputs.Pull)
	s.runner.Register(outputs.NewMediaJobType, s.outputs.NewMedia)
	afterSync := func(ctx context.Context, tn *store.Tenant, connectionID string, libraryIDs []string) error {
		if err := s.outputs.AfterSync(ctx, tn, connectionID, libraryIDs); err != nil {
			return err
		}
		if err := s.indexer.AfterSync(ctx, tn, connectionID, libraryIDs); err != nil {
			return err
		}
		return s.categorizer.AfterSync(ctx, tn, connectionID, libraryIDs)
	}
	s.catalog = &catalog.Service{
		Store: st, Sealer: w.sealer, NewPMS: catalog.Client(s.newPMS), Wake: s.runner.Wake, AfterSync: afterSync,
		AfterNewItems: s.outputs.QueueNewMedia, Observe: s.metrics.ObserveSync,
	}
	s.runner.Register(catalog.SyncJobType, s.catalog.Sync)
	s.runner.Register(catalog.SyncLibraryJobType, s.catalog.SyncLibrary)
	// A failed compaction left the database as it was; an admin starts
	// another once there is room on the disk.
	s.runner.Register(store.CompactJobType, func(ctx context.Context, _ *jobs.Job) error { return jobs.Permanent(st.Compact(ctx)) })
	// Demo mode keeps the schedule off: its fake library never changes.
	// Otherwise it reads the interval from Settings > Libraries each tick.
	if !w.cfg.Demo {
		s.syncInterval = st.SyncInterval
	}
}

// startBackground settles applies a previous process left uncertain, then
// starts the job runner, auth pruning, the sync schedule, the chat vector
// sweep and categorize recounts. The returned function stops them in
// reverse order and waits for each.
func (s *services) startBackground(ctx context.Context, w wiring) (func(), error) {
	if _, err := s.outputs.RecoverApplies(context.WithoutCancel(ctx)); err != nil {
		return nil, err
	}
	stopJobs, err := startJobs(ctx, s.runner)
	if err != nil {
		return nil, err
	}
	stopPruning, err := startPruning(ctx, w.st, w.log, w.opts.PruneTicks)
	if err != nil {
		stopJobs()
		return nil, err
	}
	stopSchedule := func() {}
	if s.syncInterval != nil {
		sched := &catalog.Schedule{Store: w.st, Catalog: s.catalog, Clock: w.opts.Clock, Logger: w.log}
		stopSchedule = startSyncSchedule(ctx, sched, w.opts.SyncTicks)
	}
	stopSweep := startVectorSweep(ctx, s.vectors, w.opts.VectorTicks)
	stopRecounts := startRecounts(ctx, s.categorizer, w.log)
	return func() { stopRecounts(); stopSweep(); stopSchedule(); stopPruning(); stopJobs() }, nil
}

// handler is the HTTP handler over s: the API and the embedded UI.
func (w wiring) handler(ctx context.Context, s *services) (http.Handler, error) {
	// MITHRANDIR_SERVER_TRUSTED_PROXIES, when set, overrides the list an
	// admin keeps in Settings > Network.
	proxies := w.cfg.Server.TrustedProxies
	proxiesFromEnv := len(proxies) > 0
	if !proxiesFromEnv && w.migrated {
		var err error
		if proxies, err = w.st.TrustedProxies(ctx); err != nil {
			return nil, err
		}
	}
	trusted, err := httpapi.ParseTrustedProxies(proxies)
	if err != nil {
		return nil, err
	}
	agents, err := mcpserver.New(s.conns, s.chats.Embed, s.vectors, s.broker, w.log)
	if err != nil {
		return nil, err
	}
	st, migrated, opts := w.st, w.migrated, w.opts
	return httpapi.New(httpapi.Deps{
		Ready: func(ctx context.Context) error {
			if !migrated {
				return errors.New("migrations pending")
			}
			return st.Ping(ctx)
		},
		NewID:        opts.NewID,
		Logger:       w.log,
		Web:          web.Handler(web.Dist()),
		Sessions:     s.sessions,
		AgentTokens:  s.agentTokens,
		MCP:          agents.Handler(),
		Addresses:    s.addresses,
		PublicOrigin: auth.Origin(w.cfg.Server.PublicURL),
		Events:       s.broker,
		PlexSignIn:   s.signIn,
		Connections:  s.conns,
		Clock:        opts.Clock,
		Random:       opts.Random,
		Catalog:      s.catalog,
		PlexWebhook: &catalog.Webhook{
			Store: st, Sealer: w.sealer, Catalog: s.catalog, Random: opts.Random, Logger: w.log,
		},
		SyncInterval:                  s.syncInterval,
		Posters:                       &catalog.Posters{Sealer: w.sealer, NewPMS: s.newPMS},
		Outputs:                       s.outputs,
		Categorize:                    s.categorizer,
		Index:                         s.indexer,
		AISettings:                    s.ai,
		Chat:                          s.chats,
		PublicDemo:                    w.publicDemo,
		DemoPlexAuth:                  demoPlexAuth(w),
		Limits:                        &httpapi.Limits{LiveSignIns: st.LiveAuthFlowCount},
		TrustedProxies:                trusted,
		TrustedProxiesFromEnvironment: proxiesFromEnv,
		Metrics:                       s.metrics,
		MetricsSettings:               s.metricsSettings,
		Tracer:                        w.tracer,
	}), nil
}

// unclaimed reports whether nobody has set up the instance yet, and if so
// tells the log how to become its admin.
func unclaimed(ctx context.Context, st *store.Store, cfg config.Config, log *slog.Logger) (bool, error) {
	has, err := st.HasUsers(ctx)
	if err != nil || has {
		return false, err
	}
	if cfg.Server.PublicURL != "" {
		log.Warn("no users yet: to become the admin, open Mithrandir and sign in with the Plex account that owns your Plex server",
			"url", cfg.Server.PublicURL)
	} else {
		log.Warn("no users yet: to become the admin, open Mithrandir at its IP address, such as http://192.168.1.10:8080, and sign in with the Plex account that owns your Plex server")
	}
	return true, nil
}

// serve serves handler on ln until ctx is done, then stops accepting
// connections and drains the requests in flight.
func serve(ctx context.Context, handler http.Handler, ln net.Listener, broker *events.Broker, info Info, log *slog.Logger, opts Options) error {
	srv := serverFor(handler)
	// Shutdown does not cancel requests in flight; closing the broker ends
	// the open event streams so draining does not wait on browser tabs.
	srv.RegisterOnShutdown(broker.Close)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	log.Info("serving", "addr", info.Addr)
	if opts.OnServe != nil {
		opts.OnServe(info)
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
		// Requests still running past the timeout end with their
		// connections, so nothing outlives the server.
		_ = srv.Close()
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// seedDemoModels points every model role at the demo's fake model server,
// unless a provider already exists. On a kept database it moves the provider
// seeded at an earlier start to the fake's new address.
func seedDemoModels(ctx context.Context, st *store.Store, baseURL, id string) error {
	if err := st.RepointDemoModel(ctx, baseURL); err != nil {
		return err
	}
	_, err := st.BootstrapAIProvider(ctx, store.AIProvider{
		ID: id, Type: ai.TypeOpenAICompatible, Name: "Demo model", BaseURL: baseURL,
		Tools: true, JSONSchema: true, Streaming: true,
	}, map[string]string{ai.ModelRoleChat: "demo-chat", ai.ModelRoleCategorize: "demo-chat", ai.ModelRoleEmbed: "demo-embed"})
	if err != nil {
		return fmt.Errorf("seed demo models: %w", err)
	}
	return nil
}

// seedBuiltinEmbed makes the builtin model the Embed model while none is
// picked and its files are installed, so a new instance builds its semantic
// index on the first sync with no setup. A picked Embed model is never
// changed, and demo mode keeps its fake model.
func seedBuiltinEmbed(ctx context.Context, st *store.Store, dir, id string, log *slog.Logger) error {
	_, _, err := st.AIRoleProvider(ctx, ai.ModelRoleEmbed)
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if !ai.BuiltinInstalled(dir) {
		log.Info("no embedding model is picked and the builtin model is not installed; the semantic index is off", "models_builtin_dir", dir)
		return nil
	}
	added, err := st.BootstrapAIRole(ctx, store.AIProvider{ID: id, Type: ai.TypeBuiltin, Name: ai.BuiltinProviderName}, ai.ModelRoleEmbed, ai.BuiltinEmbedModel)
	if err != nil {
		return fmt.Errorf("pick the builtin embedding model: %w", err)
	}
	if added {
		log.Info("the builtin model is now the embedding model", "model", ai.BuiltinEmbedModel)
	}
	return nil
}

// demoPlexAuth is demo mode's fake Plex sign-in page. The public demo
// signs visitors in without it.
func demoPlexAuth(w wiring) http.Handler {
	if w.demo == nil || w.cfg.PublicDemo {
		return nil
	}
	return w.demo.PlexAuth
}

// plexGuard is the guard for every request to a Plex Media Server. Demo
// mode's fake Plex listens on loopback, which the guard otherwise refuses;
// test mode may allow it too, for a local fakeplex (make loadtest).
func plexGuard(cfg config.Config) *plex.Guard {
	return &plex.Guard{AllowLoopback: cfg.LoopbackPlexAllowed()}
}
