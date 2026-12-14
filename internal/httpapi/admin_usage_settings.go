package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// UsageSettings say how long the instance keeps its usage history.
type UsageSettings struct {
	RetentionDays int `json:"retentionDays" enum:"0,90,180,365,730" doc:"How many days of usage history Settings › Usage keeps: model calls, active hours and counts of work with Plex, and the changes listActivity lists. Older history is deleted within the hour. 0 keeps all of it. 365 until an admin picks another"`
}

type usageSettingsOutput struct {
	Body UsageSettings
}

type setUsageSettingsInput struct {
	Body UsageSettings
}

// registerAdminUsageSettings adds how long usage history is kept.
func registerAdminUsageSettings(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	huma.Register(api, huma.Operation{
		OperationID: "getUsageSettings", Method: http.MethodGet, Path: "/api/v1/admin/usage-settings",
		Summary: "How long the instance keeps its usage history", Tags: tags, Errors: errs,
	}, d.getUsageSettings)

	huma.Register(api, huma.Operation{
		OperationID: "setUsageSettings", Method: http.MethodPut, Path: "/api/v1/admin/usage-settings",
		Summary: "Change how long the instance keeps its usage history", Tags: tags,
		Errors: append(errs, http.StatusUnprocessableEntity),
	}, d.setUsageSettings)
}

// getUsageSettings serves GET /api/v1/admin/usage-settings.
func (d Deps) getUsageSettings(ctx context.Context, _ *struct{}) (*usageSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	days, err := a.UsageRetentionDays(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("")
	}
	if err != nil {
		return nil, internalError(ctx, d, "get usage settings", err)
	}
	return &usageSettingsOutput{Body: UsageSettings{RetentionDays: days}}, nil
}

// setUsageSettings serves PUT /api/v1/admin/usage-settings.
func (d Deps) setUsageSettings(ctx context.Context, in *setUsageSettingsInput) (*usageSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	err = a.SetUsageRetentionDays(ctx, in.Body.RetentionDays)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("")
	}
	if err != nil {
		return nil, internalError(ctx, d, "set usage settings", err)
	}
	return &usageSettingsOutput{Body: in.Body}, nil
}
