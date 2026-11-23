// Package httpapi is the HTTP layer: a chi router with Huma operations and
// the middleware every request passes through. Business routes will live in
// route groups under /api/v1; the liveness and readiness probes stay at the
// root, where container platforms and the image smoke test expect them.
package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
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
	// Setup checks setup links.
	Setup *auth.Setup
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
	_, api := build(Deps{})
	b, err := json.MarshalIndent(api.OpenAPI(), "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal OpenAPI: %w", err)
	}
	return append(b, '\n'), nil
}

func build(d Deps) (http.Handler, huma.API) {
	r := chi.NewRouter()
	r.Use(requestID(d.NewID), recoverer(d.Logger))

	if d.Web != nil {
		r.NotFound(d.Web.ServeHTTP)
	}

	cfg := huma.DefaultConfig("Mithrandir API", version.Version)
	cfg.OpenAPIPath = "/api/v1/openapi"
	cfg.SchemasPath = "/api/v1/schemas"
	cfg.DocsPath = ""
	api := humachi.New(r, cfg)

	huma.Register(api, huma.Operation{
		OperationID: "healthz",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Liveness: the process is up",
		Tags:        []string{"health"},
	}, func(context.Context, *struct{}) (*healthOutput, error) {
		out := &healthOutput{}
		out.Body.Status = "ok"
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "readyz",
		Method:      http.MethodGet,
		Path:        "/readyz",
		Summary:     "Readiness: migrations are done and the database answers",
		Tags:        []string{"health"},
		Errors:      []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*healthOutput, error) {
		if err := d.Ready(ctx); err != nil {
			d.Logger.WarnContext(ctx, "not ready", "err", err)
			return nil, huma.Error503ServiceUnavailable("not ready")
		}
		out := &healthOutput{}
		out.Body.Status = "ok"
		return out, nil
	})
	huma.Register(api, huma.Operation{
		OperationID: "getVersion",
		Method:      http.MethodGet,
		Path:        "/api/v1/version",
		Summary:     "The server's version and commit",
		Tags:        []string{"meta"},
	}, func(context.Context, *struct{}) (*versionOutput, error) {
		out := &versionOutput{}
		out.Body.Version, out.Body.Commit = version.Version, version.Commit
		return out, nil
	})
	registerSetup(api, d)
	return r, api
}
