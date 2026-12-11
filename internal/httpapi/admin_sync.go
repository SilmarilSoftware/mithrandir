package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// SyncSettings are the instance's sync schedule settings.
type SyncSettings struct {
	IntervalSeconds int64 `json:"intervalSeconds" maximum:"2592000" doc:"How long after a server's last sync the schedule syncs it again, in seconds. 0 turns the schedule off; otherwise at least 900 (15 minutes) and at most 30 days. Every 6 hours until an admin picks another. Demo mode never runs the schedule"`
}

type syncSettingsOutput struct {
	Body SyncSettings
}

type setSyncSettingsInput struct {
	Body SyncSettings
}

// registerAdminSync adds the instance's sync schedule settings.
func registerAdminSync(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	huma.Register(api, huma.Operation{
		OperationID: "getSyncSettings", Method: http.MethodGet, Path: "/api/v1/admin/sync-settings",
		Summary: "The instance's sync schedule", Tags: tags, Errors: errs,
	}, d.getSyncSettings)

	huma.Register(api, huma.Operation{
		OperationID: "setSyncSettings", Method: http.MethodPut, Path: "/api/v1/admin/sync-settings",
		Summary: "Change the instance's sync schedule", Tags: tags,
		Errors: append(errs, http.StatusUnprocessableEntity),
	}, d.setSyncSettings)
}

// getSyncSettings serves GET /api/v1/admin/sync-settings.
func (d Deps) getSyncSettings(ctx context.Context, _ *struct{}) (*syncSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	interval, err := a.SyncInterval(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "get sync settings", err)
	}
	return &syncSettingsOutput{Body: SyncSettings{IntervalSeconds: int64(interval / time.Second)}}, nil
}

// setSyncSettings serves PUT /api/v1/admin/sync-settings.
func (d Deps) setSyncSettings(ctx context.Context, in *setSyncSettingsInput) (*syncSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	interval := time.Duration(in.Body.IntervalSeconds) * time.Second
	if interval != 0 && interval < store.MinSyncInterval {
		return nil, huma.Error422UnprocessableEntity(fmt.Sprintf(
			"sync at most every %d minutes, or use 0 to turn the schedule off", int(store.MinSyncInterval/time.Minute)))
	}
	if err := a.SetSyncInterval(ctx, interval); err != nil {
		return nil, internalError(ctx, d, "set sync settings", err)
	}
	return &syncSettingsOutput{Body: in.Body}, nil
}
