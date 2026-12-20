// Package httpapi is the HTTP layer: a chi router with Huma operations and
// the middleware every request passes through. Business routes will live in
// route groups under /api/v1; the liveness and readiness probes stay at the
// root, where container platforms and the image smoke test expect them.
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/trace"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/version"
)

// Deps are what the HTTP layer needs from the rest of the app.
type Deps struct {
	// Ready reports whether the app can serve traffic: nil means ready.
	Ready func(context.Context) error
	// NewID generates request IDs.
	NewID  func() string
	Logger *slog.Logger
	// Web serves every path no API route matches: the embedded UI. Nil
	// means 404.
	Web http.Handler
	// Sessions checks session cookies for the signed-in and admin groups.
	Sessions *auth.Sessions
	// AgentTokens makes the tokens MCP clients act as their user with, and
	// checks them on MCPPath.
	AgentTokens *auth.AgentTokens
	// MCP serves MCP clients at MCPPath, behind an agent token. Nil serves
	// nothing there.
	MCP http.Handler
	// Addresses are the origins allowed on unsafe requests; the one a
	// request's Host matches picks its cookies and HSTS. Nil means
	// PublicOrigin alone.
	Addresses *auth.Addresses
	// PublicOrigin is the configured public URL's origin. When set it is
	// the only address, and Settings > Network cannot change the list.
	// When Addresses is nil it is the only Origin allowed on unsafe
	// requests; empty then allows the request's own host.
	PublicOrigin string
	// Events feeds each session's live event stream. Nil ends every stream
	// at once.
	Events *events.Broker
	// PlexSignIn runs the Plex PIN sign-in.
	PlexSignIn *auth.PlexSignIn
	// Connections discovers and connects the user's Plex servers.
	Connections *connections.Service
	// Clock tells the time for invitation expiry. Nil means time.Now.
	Clock func() time.Time
	// Random supplies invitation capabilities. Nil means crypto/rand.Reader.
	Random io.Reader
	// Catalog syncs connected servers' libraries.
	Catalog *catalog.Service
	// PlexWebhook keeps the Plex webhook secret and queues the syncs its
	// events ask for.
	PlexWebhook *catalog.Webhook
	// SyncInterval reads the sync schedule's interval, 0 when it is off.
	// Nil means the schedule never runs, as in demo mode.
	SyncInterval func(context.Context) (time.Duration, error)
	// Outputs applies approved proposals to Plex.
	Outputs *outputs.Service
	// Categorize queues auto-categorization.
	Categorize *categorize.Service
	// Posters fetches item posters from Plex.
	Posters *catalog.Posters
	// Index reports each library's semantic index.
	Index *index.Service
	// AISettings stores model provider settings.
	AISettings *ai.Settings
	// Chat takes chat messages and queues the turns that answer them.
	Chat *chat.Service
	// Limits guard the public routes. Nil turns them off.
	Limits *Limits
	// TrustedProxies are the reverse proxies whose X-Forwarded-For names
	// the client at startup. Admins change them in Settings > Network,
	// which swaps them without a restart.
	TrustedProxies []netip.Prefix
	// TrustedProxiesFromEnvironment means MITHRANDIR_SERVER_TRUSTED_PROXIES
	// set TrustedProxies, so Settings > Network cannot change them.
	TrustedProxiesFromEnvironment bool
	// PublicDemo, on the public demo only, signs visitors in and refuses
	// the changes it keeps the same for everyone. Nil elsewhere.
	PublicDemo *PublicDemo
	// DemoPlexAuth, in demo mode only, is the fake Plex sign-in page, served
	// at DemoPlexAuthPath. Nil serves nothing there.
	DemoPlexAuth http.Handler
	// Metrics records request metrics, served at MetricsPath while the
	// metrics settings turn it on. Nil means MetricsPath always answers 404.
	Metrics *metrics.Metrics
	// MetricsSettings are the stored metrics settings at startup: whether
	// MetricsPath is served and its token's hash. Admins change them in
	// Settings > Monitoring, which swaps them without a restart.
	MetricsSettings store.MetricsSettings
	// Tracer, if set, records a span for every request.
	Tracer trace.Tracer

	// metricsGate and proxyGate hold the /metrics and trusted-proxy
	// settings the admin routes swap at run time. build sets them.
	metricsGate *metricsGate
	proxyGate   *proxyGate
}

// cookiesFor returns the session and sign-in cookies for the request in ctx.
func (d Deps) cookiesFor(ctx context.Context) auth.Cookies {
	return d.Addresses.Cookies(requestHost(ctx))
}

// DemoPlexAuthPath is where demo mode serves the fake Plex sign-in page.
const DemoPlexAuthPath = "/demo/plex/auth"

// groups are the Huma APIs for each chi route group. They share one OpenAPI
// document.
type groups struct {
	// public needs no session.
	public huma.API
	// signedIn needs a live session, and the CSRF token on unsafe methods.
	signedIn huma.API
	// admin is signedIn plus the admin role; anyone else gets 404.
	admin huma.API
}

type versionOutput struct {
	Body struct {
		Version string `json:"version" example:"v0.1.0" doc:"Release version, or dev"`
		Commit  string `json:"commit" example:"1a2b3c4" doc:"Git commit the binary was built from"`
	}
}

type healthOutput struct {
	Body struct {
		Status string `json:"status" example:"ok" doc:"Always ok when the response is 200"`
	}
}

// New returns the app's HTTP handler.
func New(d Deps) http.Handler {
	r, _ := build(d)
	return r
}

// OpenAPIJSON returns the OpenAPI 3.1 document for every registered
// operation, as committed in api/openapi.json.
func OpenAPIJSON() ([]byte, error) {
	_, g := build(Deps{})
	b, err := json.MarshalIndent(g.public.OpenAPI(), "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal OpenAPI: %w", err)
	}
	return append(b, '\n'), nil
}

func build(d Deps) (*chi.Mux, *groups) {
	if d.Addresses == nil {
		d.Addresses = auth.NewAddresses(d.PublicOrigin, nil, d.Logger)
	}
	if d.Clock == nil {
		d.Clock = time.Now
	}
	if d.Random == nil {
		d.Random = rand.Reader
	}
	r := chi.NewRouter()
	trusted := newProxyGate(d.TrustedProxies)
	d.proxyGate = trusted
	r.Use(traceRequests(d.Tracer), requestID(d.NewID), observe(d.Metrics, d.Clock), withHost, securityHeaders(d.Addresses.HSTS), realIP(trusted), bodyDeadline(bodyReadTimeout),
		recoverer(d.Logger), skipOriginCheck(d.Addresses.CheckOrigin))

	if d.Web != nil {
		r.NotFound(d.Web.ServeHTTP)
	}
	gate := newMetricsGate(d.MetricsSettings)
	d.metricsGate = gate
	r.Get(MetricsPath, serveMetrics(d.Metrics, gate, trusted))
	if d.DemoPlexAuth != nil {
		r.Handle(DemoPlexAuthPath, d.DemoPlexAuth)
	}
	if d.MCP != nil {
		tokens := func() *auth.AgentTokens { return d.AgentTokens }
		r.With(mcpOrigin(d.Addresses), auth.RequireAgentToken(tokens, d.Logger)).Handle(MCPPath, d.MCP)
	}

	cfg := huma.DefaultConfig("Mithrandir API", version.Version)
	cfg.OpenAPIPath = "/api/v1/openapi"
	cfg.SchemasPath = "/api/v1/schemas"
	cfg.DocsPath = ""
	api := humachi.New(r, cfg)
	g := &groups{public: api}
	sessions := func() *auth.Sessions { return d.Sessions }
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireSession(sessions, d.Addresses, d.Logger), auth.RequireCSRF)
		g.signedIn = groupAPI(r, cfg)
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireAdmin)
			g.admin = groupAPI(r, cfg)
		})
	})
	// Before any operation registers, so the guard wraps every one.
	for _, a := range []huma.API{g.public, g.signedIn, g.admin} {
		a.UseMiddleware(demoGuard(a, d.PublicDemo))
	}

	huma.Register(api, huma.Operation{
		OperationID: "healthz",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Liveness: the process is up",
		Tags:        []string{"health"},
	}, d.healthz)

	huma.Register(api, huma.Operation{
		OperationID: "readyz",
		Method:      http.MethodGet,
		Path:        "/readyz",
		Summary:     "Readiness: migrations are done and the database answers",
		Tags:        []string{"health"},
		Errors:      []int{http.StatusServiceUnavailable},
	}, d.readyz)
	huma.Register(api, huma.Operation{
		OperationID: "getVersion",
		Method:      http.MethodGet,
		Path:        "/api/v1/version",
		Summary:     "The server's version and commit",
		Tags:        []string{"meta"},
	}, d.getVersion)
	registerLicences(api)
	registerSession(g.signedIn, d)
	registerEvents(g.signedIn, d)
	registerJobs(g.signedIn, d)
	limits := newPublicLimits(d)
	registerSetup(g.public, d)
	registerAddressStatus(g.public, d)
	registerPlexSignIn(g.public, d, limits)
	registerDemoSession(g.public, d, limits)
	registerPlexWebhook(g.public, d, limits)
	registerConnections(g.signedIn, d)
	registerLibraries(g.signedIn, d)
	registerHome(g.signedIn, d)
	registerPosters(g.signedIn, d)
	registerProposals(g.signedIn, d)
	registerProposalDelete(g.signedIn, d)
	registerChat(g.signedIn, d)
	registerApply(g.signedIn, d)
	registerOutputs(g.signedIn, d)
	registerOutputUpdate(g.signedIn, d)
	registerOutputDelete(g.signedIn, d)
	registerOutputResync(g.signedIn, d)
	registerOutputPull(g.signedIn, d)
	registerOutputAdopt(g.signedIn, d)
	registerOutputsAcrossLibraries(g.signedIn, d)
	registerOutputAutoApply(g.signedIn, d)
	registerAutoAdditionUndo(g.signedIn, d)
	registerActivity(g.signedIn, d)
	registerAgentTokens(g.signedIn, d)
	registerCategorize(g.signedIn, d)
	registerIndex(g.signedIn, d)
	registerAdmin(g.admin, d)
	registerAdminAI(g.admin, d)
	registerAdminLibraries(g.admin, d)
	registerAdminAddresses(g.admin, d)
	registerAdminCategorize(g.admin, d)
	registerAdminSync(g.admin, d)
	registerAdminMetrics(g.admin, d)
	registerAdminDatabase(g.admin, d)
	registerAdminUsage(g.admin, d)
	registerAdminUsageSettings(g.admin, d)
	registerAdminTrustedProxies(g.admin, d)
	registerAdminChat(g.admin, d)
	registerAdminPlexWebhook(g.admin, d)
	return r, g
}

// healthz serves GET /healthz.
func (d Deps) healthz(context.Context, *struct{}) (*healthOutput, error) {
	out := &healthOutput{}
	out.Body.Status = "ok"
	return out, nil
}

// readyz serves GET /readyz.
func (d Deps) readyz(ctx context.Context, _ *struct{}) (*healthOutput, error) {
	if err := d.Ready(ctx); err != nil {
		d.Logger.WarnContext(ctx, "not ready", "err", err)
		return nil, huma.Error503ServiceUnavailable("not ready")
	}
	out := &healthOutput{}
	out.Body.Status = "ok"
	return out, nil
}

// getVersion serves GET /api/v1/version.
func (d Deps) getVersion(context.Context, *struct{}) (*versionOutput, error) {
	out := &versionOutput{}
	out.Body.Version, out.Body.Commit = version.Version, version.Commit
	return out, nil
}

// groupAPI is a Huma API on a chi route group, sharing cfg's OpenAPI
// document. It serves no docs of its own: the root API does that, and a copy
// here would sit behind the group's middleware.
func groupAPI(r chi.Router, cfg huma.Config) huma.API {
	schemas := cfg.SchemasPath
	cfg.OpenAPIPath, cfg.DocsPath = "", ""
	return huma.NewAPI(cfg, skipPrefix{humachi.NewAdapter(r), schemas})
}

// skipPrefix drops routes under prefix, so a group API keeps the schema
// links in its responses without serving the schemas itself.
type skipPrefix struct {
	huma.Adapter
	prefix string
}

func (a skipPrefix) Handle(op *huma.Operation, h func(huma.Context)) {
	if strings.HasPrefix(op.Path, a.prefix) {
		return
	}
	a.Adapter.Handle(op, h)
}
