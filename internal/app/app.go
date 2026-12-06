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
	"sync/atomic"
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
}

// Info describes the running app.
type Info struct {
	Addr string
	// PlexURL and ModelURL are the in-process fakes in demo mode, else "".
	PlexURL  string
	ModelURL string
	// Unclaimed reports that nobody had set up the instance at startup: the
	// first Plex server owner to sign in becomes the admin (ADR 0028).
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

// startPruning deletes stale sign-ins, sessions and invitations now, then on
// each tick until ctx is done or the returned function is called, which
// waits for a prune in progress. A nil ticks prunes hourly.
func startPruning(ctx context.Context, st *store.Store, log *slog.Logger, ticks <-chan time.Time) (func(), error) {
	prune := func(ctx context.Context) error {
		n, err := st.PruneAuth(ctx)
		if err == nil && n > 0 {
			log.InfoContext(ctx, "deleted stale sign-ins, sessions and invitations", "rows", n)
		}
		return err
	}
	if err := prune(context.WithoutCancel(ctx)); err != nil {
		return nil, err
	}
	stop := func() {}
	if ticks == nil {
		t := time.NewTicker(time.Hour)
		ticks, stop = t.C, t.Stop
	}
	pruneCtx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-pruneCtx.Done():
				return
			case <-ticks:
				if err := prune(pruneCtx); err != nil && pruneCtx.Err() == nil {
					log.ErrorContext(pruneCtx, "delete stale sign-ins, sessions and invitations", "err", err)
				}
			}
		}
	}()
	return func() { cancel(); <-stopped; stop() }, nil
}

// startSyncSchedule runs the sync schedule on each tick until ctx is done or
// the returned function is called, which waits for a tick in progress. A nil
// ticks looks once a minute.
func startSyncSchedule(ctx context.Context, sched *catalog.Schedule, ticks <-chan time.Time) func() {
	stop := func() {}
	if ticks == nil {
		t := time.NewTicker(time.Minute)
		ticks, stop = t.C, t.Stop
	}
	schedCtx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-schedCtx.Done():
				return
			case <-ticks:
				if _, err := sched.Tick(schedCtx); err != nil && schedCtx.Err() == nil {
					sched.Logger.ErrorContext(schedCtx, "sync schedule", "err", err)
				}
			}
		}
	}()
	return func() { cancel(); <-stopped; stop() }
}

// startVectorSweep drops idle chat vectors on each tick until ctx is done
// or the returned function is called. A nil ticks sweeps once a minute.
func startVectorSweep(ctx context.Context, vectors *chat.Vectors, ticks <-chan time.Time) func() {
	stop := func() {}
	if ticks == nil {
		t := time.NewTicker(time.Minute)
		ticks, stop = t.C, t.Stop
	}
	sweepCtx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-sweepCtx.Done():
				return
			case <-ticks:
				vectors.Sweep()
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
// requests and closes the database.
func Run(ctx context.Context, cfg config.Config, opts Options) error {
	opts.defaults()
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
	var tracer trace.Tracer
	if tel != nil {
		tracer = tel.Tracer()
		log.Info("OTLP export on")
	}

	var info Info
	var demoFakes *demo.Fakes
	if cfg.Demo {
		fakes, err := demo.Start(startCtx)
		if err != nil {
			return err
		}
		demoFakes = fakes
		defer func() { _ = fakes.Close() }()
		info.PlexURL, info.ModelURL = fakes.PlexURL, fakes.ModelURL
		if cfg.Database.Path == config.Defaults().Database.Path {
			dir, err := os.MkdirTemp("", "mithrandir-demo-")
			if err != nil {
				return fmt.Errorf("demo database: %w", err)
			}
			defer func() { _ = os.RemoveAll(dir) }()
			cfg.Database.Path = filepath.Join(dir, "mithrandir.db")
		}
		log.Info("demo mode", "plex_url", info.PlexURL, "model_url", info.ModelURL, "database", cfg.Database.Path)
	}

	for _, w := range cfg.Warnings() {
		log.Warn(w)
	}
	if !cfg.Demo {
		if err := checkDataDir(filepath.Dir(cfg.Database.Path)); err != nil {
			return err
		}
	}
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
	broker := events.NewBroker()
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

	sealer, err := deploymentSealer(startCtx, cfg, st, migrated.Load(), opts.Random, log)
	if err != nil {
		return err
	}

	// The demo's model settings are fixed to its bundled fake model, so a
	// visitor cannot point the instance's model calls anywhere else.
	var demoModelBaseURL string
	if demoFakes != nil {
		demoModelBaseURL = info.ModelURL + "/v1"
	}
	if demoFakes != nil && migrated.Load() {
		if err := seedDemoModels(startCtx, st, demoModelBaseURL, opts.NewID()); err != nil {
			return err
		}
	} else if migrated.Load() {
		if err := seedBuiltinEmbed(startCtx, st, cfg.Models.BuiltinDir, opts.NewID(), log); err != nil {
			return err
		}
	}

	sessions := &auth.Sessions{Store: st, Sealer: sealer, Clock: opts.Clock, NewID: opts.NewID, Random: opts.Random}
	tvURL := info.PlexURL
	if u := cfg.TestPlexTVURL(); u != "" && demoFakes == nil {
		tvURL = u
	}
	signIn, err := plexSignIn(startCtx, st, migrated.Load(), tvURL, sessions, opts)
	if err != nil {
		return err
	}
	if tvURL != info.PlexURL {
		// The fake plex.tv approves PINs itself; its auth page stays on loopback.
		signIn.AuthURL = strings.TrimRight(tvURL, "/") + "/auth"
	}
	// Demo mode never pins its address: any visitor is its admin, and it
	// keeps accepting an Origin that matches the request's own host.
	loadAddresses := st.InstanceAddresses
	if cfg.Demo {
		loadAddresses = nil
	}
	addresses := auth.NewAddresses(auth.Origin(cfg.Server.PublicURL), loadAddresses, log)
	if migrated.Load() {
		if err := addresses.Refresh(startCtx); err != nil {
			return fmt.Errorf("read instance addresses: %w", err)
		}
	}
	signIn.Addresses = addresses
	// A configured public URL already pins the origin, and a demo has no
	// address to protect, so either may be set up from any name.
	signIn.ClaimFromAnyHost = cfg.Demo || cfg.Server.PublicURL != ""
	if demoFakes != nil {
		signIn.AuthURL = httpapi.DemoPlexAuthPath
	}
	pmsHTTP := plex.NewGuardedHTTPClient(plexGuard(cfg))
	if tracer != nil {
		pmsHTTP.Transport = telemetry.Transport(pmsHTTP.Transport, tracer, "plex")
	}
	newPMS := func(baseURL, token string) (plex.PMS, error) {
		return plex.NewPMSClient(baseURL, token, signIn.Identity, pmsHTTP)
	}
	conns := &connections.Service{TV: signIn.TV, Sealer: sealer, Clock: opts.Clock, NewID: opts.NewID, NewPMS: newPMS}
	// Metrics are always recorded: an admin can turn /metrics on in
	// Settings > Monitoring at any time, and OTLP export reads them too.
	m := metrics.New(version.Version, metrics.Gauges{JobsQueued: st.QueuedJobs, IndexItems: st.IndexItems}, log)
	if err := tel.ExportMetrics(startCtx, m.Gatherer()); err != nil {
		return err
	}
	// Until the migrations run, /metrics stays off.
	var metricsSettings store.MetricsSettings
	if migrated.Load() {
		if metricsSettings, err = st.MetricsSettings(startCtx); err != nil {
			return err
		}
	}
	runner := jobs.New(st, jobs.Options{Logger: log, Events: broker, Observe: m.ObserveJob, Clock: opts.Clock, Tracer: tracer})
	aiSettings := &ai.Settings{Sealer: sealer, NewID: opts.NewID, Usage: st, Observe: m.ObserveAI, Tracer: tracer, Clock: opts.Clock, Logger: log, BuiltinModelDir: cfg.Models.BuiltinDir, FixedBaseURL: demoModelBaseURL}
	categorizer := &categorize.Service{Store: st, Wake: runner.Wake, Model: func(ctx context.Context) (ai.Model, error) {
		return aiSettings.RoleModel(ctx, ai.ModelRoleCategorize)
	}, Quote: func(ctx context.Context) (ai.RoleQuote, error) {
		return aiSettings.RoleQuote(ctx, ai.ModelRoleCategorize)
	}}
	runner.Register(categorize.JobType, categorizer.Run)
	runner.Register(categorize.SummaryJobType, categorizer.Summarize)
	vectors := &chat.Vectors{Clock: opts.Clock}
	chats := &chat.Service{Store: st, Wake: runner.Wake, Events: broker, Logger: log, Embed: aiSettings.RoleEmbedModel, Vectors: vectors, Model: func(ctx context.Context) (ai.Model, error) {
		return aiSettings.RoleModel(ctx, ai.ModelRoleChat)
	}}
	runner.Register(chat.JobType, chats.Run)
	indexer := &index.Service{Store: st, Wake: runner.Wake, Embedder: aiSettings.RoleEmbedModel, AfterIndex: categorizer.AfterIndex, Clock: opts.Clock}
	runner.Register(index.JobType, indexer.Run)
	outs := &outputs.Service{
		Store: st, Sealer: sealer, Connections: conns, NewPMS: newPMS, Wake: runner.Wake,
		Publish: broker.Publish, Logger: log,
		Model: func(ctx context.Context) (ai.Model, error) {
			return aiSettings.RoleModel(ctx, ai.ModelRoleCategorize)
		},
	}
	runner.Register(outputs.ApplyJobType, outs.Apply)
	runner.Register(outputs.ReconcileJobType, outs.Reconcile)
	runner.Register(outputs.UpdateJobType, outs.Update)
	runner.Register(outputs.DeleteJobType, outs.Delete)
	runner.Register(outputs.ResyncJobType, outs.Resync)
	runner.Register(outputs.NewMediaJobType, outs.NewMedia)
	afterSync := func(ctx context.Context, tn *store.Tenant, connectionID string) error {
		if err := outs.AfterSync(ctx, tn, connectionID); err != nil {
			return err
		}
		if err := indexer.AfterSync(ctx, tn, connectionID); err != nil {
			return err
		}
		return categorizer.AfterSync(ctx, tn, connectionID)
	}
	cat := &catalog.Service{
		Store: st, Sealer: sealer, NewPMS: newPMS, Wake: runner.Wake, AfterSync: afterSync,
		AfterNewItems: outs.QueueNewMedia, Observe: m.ObserveSync,
	}
	runner.Register(catalog.SyncJobType, cat.Sync)
	// Demo mode keeps the schedule off: its fake library never changes.
	// Otherwise it reads the interval from Settings > Libraries each tick.
	var syncInterval func(context.Context) (time.Duration, error)
	if !cfg.Demo {
		syncInterval = st.SyncInterval
	}
	if migrated.Load() {
		if _, err := outs.RecoverApplies(startCtx); err != nil {
			return err
		}
		stopJobs, err := startJobs(ctx, runner)
		if err != nil {
			return err
		}
		defer stopJobs()
		stopPruning, err := startPruning(ctx, st, log, opts.PruneTicks)
		if err != nil {
			return err
		}
		defer stopPruning()
		if syncInterval != nil {
			sched := &catalog.Schedule{Store: st, Catalog: cat, Clock: opts.Clock, Logger: log}
			defer startSyncSchedule(ctx, sched, opts.SyncTicks)()
		}
		defer startVectorSweep(ctx, vectors, opts.VectorTicks)()
	}
	// MITHRANDIR_SERVER_TRUSTED_PROXIES, when set, overrides the list an
	// admin keeps in Settings > Network.
	proxies := cfg.Server.TrustedProxies
	proxiesFromEnv := len(proxies) > 0
	if !proxiesFromEnv && migrated.Load() {
		if proxies, err = st.TrustedProxies(startCtx); err != nil {
			return err
		}
	}
	trusted, err := httpapi.ParseTrustedProxies(proxies)
	if err != nil {
		return err
	}
	handler := httpapi.New(httpapi.Deps{
		Ready: func(ctx context.Context) error {
			if !migrated.Load() {
				return errors.New("migrations pending")
			}
			return st.Ping(ctx)
		},
		NewID:        opts.NewID,
		Logger:       log,
		Web:          web.Handler(web.Dist()),
		Sessions:     sessions,
		Addresses:    addresses,
		PublicOrigin: auth.Origin(cfg.Server.PublicURL),
		Events:       broker,
		PlexSignIn:   signIn,
		Connections:  conns,
		Clock:        opts.Clock,
		Random:       opts.Random,
		Catalog:      cat,
		PlexWebhook: &catalog.Webhook{
			Store: st, Sealer: sealer, Catalog: cat, Clock: opts.Clock, Random: opts.Random, Logger: log,
		},
		SyncInterval:                  syncInterval,
		Posters:                       &catalog.Posters{Sealer: sealer, NewPMS: newPMS},
		Outputs:                       outs,
		Categorize:                    categorizer,
		Index:                         indexer,
		AISettings:                    aiSettings,
		Chat:                          chats,
		DemoPlexAuth:                  demoPlexAuth(demoFakes),
		Limits:                        &httpapi.Limits{LiveSignIns: st.LiveAuthFlowCount},
		TrustedProxies:                trusted,
		TrustedProxiesFromEnvironment: proxiesFromEnv,
		Metrics:                       m,
		MetricsSettings:               metricsSettings,
		Tracer:                        tracer,
	})

	ln := opts.Listener
	if ln == nil {
		if ln, err = net.Listen("tcp", cfg.Server.Address); err != nil {
			return fmt.Errorf("listen: %w", err)
		}
	}
	info.Addr = ln.Addr().String()
	if migrated.Load() {
		has, err := st.HasUsers(startCtx)
		if err != nil {
			_ = ln.Close()
			return err
		}
		info.Unclaimed = !has
		switch {
		case has:
		case cfg.Server.PublicURL != "":
			log.Warn("no users yet: to become the admin, open Mithrandir and sign in with the Plex account that owns your Plex server",
				"url", cfg.Server.PublicURL)
		default:
			log.Warn("no users yet: to become the admin, open Mithrandir at its IP address, such as http://192.168.1.10:8080, and sign in with the Plex account that owns your Plex server")
		}
	}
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

func demoPlexAuth(f *demo.Fakes) http.Handler {
	if f == nil {
		return nil
	}
	return f.PlexAuth
}

// plexGuard is the guard for every request to a Plex Media Server. Demo
// mode's fake Plex listens on loopback, which the guard otherwise refuses;
// test mode may allow it too, for a local fakeplex (make loadtest).
func plexGuard(cfg config.Config) *plex.Guard {
	return &plex.Guard{AllowLoopback: cfg.LoopbackPlexAllowed()}
}
