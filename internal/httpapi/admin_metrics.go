package httpapi

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// MetricsSettings say whether /metrics is served and whether it needs a
// token. The token itself is never returned after it is made.
type MetricsSettings struct {
	Enabled  bool `json:"enabled" doc:"Whether /metrics is served. Off by default; off, it answers 404"`
	HasToken bool `json:"hasToken" doc:"Whether /metrics needs a bearer token. Without one, only loopback and the trusted proxies can scrape it"`
}

type metricsSettingsOutput struct {
	Body MetricsSettings
}

type setMetricsSettingsInput struct {
	Body struct {
		Enabled bool `json:"enabled" doc:"Serve /metrics"`
	}
}

type metricsTokenOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         struct {
		MetricsSettings
		Token string `json:"token" doc:"The new bearer token. It is shown only in this response; Mithrandir keeps only its SHA-256"`
	}
}

func metricsSettingsBody(s store.MetricsSettings) MetricsSettings {
	return MetricsSettings{Enabled: s.Enabled, HasToken: s.TokenHash != nil}
}

// registerAdminMetrics adds the /metrics settings in Settings > Monitoring.
// Each save swaps d.metricsGate, so /metrics follows it with no restart.
func registerAdminMetrics(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	const path = "/api/v1/admin/metrics-settings"

	huma.Register(api, huma.Operation{
		OperationID: "getMetricsSettings", Method: http.MethodGet, Path: path,
		Summary: "Whether /metrics is served and needs a token", Tags: tags, Errors: errs,
	}, d.getMetricsSettings)

	huma.Register(api, huma.Operation{
		OperationID: "setMetricsSettings", Method: http.MethodPut, Path: path,
		Summary: "Turn /metrics on or off", Tags: tags, Errors: errs,
	}, d.setMetricsSettings)

	huma.Register(api, huma.Operation{
		OperationID: "makeMetricsToken", Method: http.MethodPost, Path: path + "/token",
		Summary:     "Make a new /metrics token, replacing any old one",
		Description: "The token is returned once and never again; the old token stops working at once.",
		Tags:        tags, Errors: errs,
	}, d.makeMetricsToken)

	huma.Register(api, huma.Operation{
		OperationID: "removeMetricsToken", Method: http.MethodDelete, Path: path + "/token",
		Summary:     "Remove the /metrics token",
		Description: "Without a token, only loopback and the trusted proxies can scrape /metrics.",
		Tags:        tags, Errors: errs,
	}, d.removeMetricsToken)
}

// setMetricsSettings serves PUT /api/v1/admin/metrics-settings.
func (d Deps) setMetricsSettings(ctx context.Context, in *setMetricsSettingsInput) (*metricsSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	s, err := d.metricsGate.save(func() error { return a.SetMetricsEnabled(ctx, in.Body.Enabled) },
		func() (store.MetricsSettings, error) { return a.MetricsSettings(ctx) })
	if err != nil {
		return nil, internalError(ctx, d, "set metrics settings", err)
	}
	return &metricsSettingsOutput{Body: metricsSettingsBody(s)}, nil
}

// makeMetricsToken serves POST /api/v1/admin/metrics-settings/token.
func (d Deps) makeMetricsToken(ctx context.Context, _ *struct{}) (*metricsTokenOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	token, err := newMetricsToken(d.Random)
	if err != nil {
		return nil, internalError(ctx, d, "make metrics token", err)
	}
	s, err := d.metricsGate.save(func() error { return a.SetMetricsTokenHash(ctx, hashMetricsToken(token)) },
		func() (store.MetricsSettings, error) { return a.MetricsSettings(ctx) })
	if err != nil {
		return nil, internalError(ctx, d, "make metrics token", err)
	}
	out := &metricsTokenOutput{CacheControl: "no-store"}
	out.Body.MetricsSettings, out.Body.Token = metricsSettingsBody(s), token
	return out, nil
}

// removeMetricsToken serves DELETE /api/v1/admin/metrics-settings/token.
func (d Deps) removeMetricsToken(ctx context.Context, _ *struct{}) (*metricsSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	s, err := d.metricsGate.save(func() error { return a.SetMetricsTokenHash(ctx, nil) },
		func() (store.MetricsSettings, error) { return a.MetricsSettings(ctx) })
	if err != nil {
		return nil, internalError(ctx, d, "remove metrics token", err)
	}
	return &metricsSettingsOutput{Body: metricsSettingsBody(s)}, nil
}

// getMetricsSettings serves GET /api/v1/admin/metrics-settings.
func (d Deps) getMetricsSettings(ctx context.Context, _ *struct{}) (*metricsSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	s, err := a.MetricsSettings(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "get metrics settings", err)
	}
	return &metricsSettingsOutput{Body: metricsSettingsBody(s)}, nil
}

// newMetricsToken is 32 random bytes, base64url.
func newMetricsToken(random io.Reader) (string, error) {
	b := make([]byte, 32)
	if _, err := io.ReadFull(random, b); err != nil {
		return "", fmt.Errorf("read random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
