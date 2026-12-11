package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// CategorizeSettings are the instance's auto-categorize settings.
type CategorizeSettings struct {
	AfterSync bool `json:"afterSync" doc:"Whether each sync looks for new collections in every library that is on, on its own. Off by default: nothing categorizes until a person asks"`
	BatchSize int  `json:"batchSize" doc:"How many possible collections one run checks, strongest first, and so the most it suggests. The next run picks up where this one stopped. Each is its own call to the model. 25 until an admin picks another"`
}

type categorizeSettingsOutput struct {
	Body CategorizeSettings
}

// CategorizeSettingsChange changes the settings it names and keeps the rest.
type CategorizeSettingsChange struct {
	AfterSync *bool `json:"afterSync,omitempty" doc:"Turns looking for new collections after each sync on or off"`
	BatchSize *int  `json:"batchSize,omitempty" minimum:"1" maximum:"100" doc:"How many possible collections one run checks and suggests, at most: from 1 to 100"`
}

type setCategorizeSettingsInput struct {
	Body CategorizeSettingsChange
}

// registerAdminCategorize adds the instance's auto-categorize settings.
func registerAdminCategorize(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	huma.Register(api, huma.Operation{
		OperationID: "getCategorizeSettings", Method: http.MethodGet, Path: "/api/v1/admin/categorize-settings",
		Summary: "The instance's auto-categorize settings", Tags: tags, Errors: errs,
	}, d.getCategorizeSettings)

	huma.Register(api, huma.Operation{
		OperationID: "setCategorizeSettings", Method: http.MethodPut, Path: "/api/v1/admin/categorize-settings",
		Summary: "Change the instance's auto-categorize settings", Tags: tags,
		Errors: append(errs, http.StatusUnprocessableEntity),
	}, d.setCategorizeSettings)
}

// getCategorizeSettings serves GET /api/v1/admin/categorize-settings.
func (d Deps) getCategorizeSettings(ctx context.Context, _ *struct{}) (*categorizeSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	return readCategorizeSettings(ctx, d, a)
}

// setCategorizeSettings serves PUT /api/v1/admin/categorize-settings.
func (d Deps) setCategorizeSettings(ctx context.Context, in *setCategorizeSettingsInput) (*categorizeSettingsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	if n := in.Body.BatchSize; n != nil {
		if *n < store.MinCategorizeBatchSize || *n > store.MaxCategorizeBatchSize {
			return nil, huma.Error422UnprocessableEntity(fmt.Sprintf(
				"a run checks from %d to %d possible collections", store.MinCategorizeBatchSize, store.MaxCategorizeBatchSize))
		}
		if err := a.SetCategorizeBatchSize(ctx, *n); err != nil {
			return nil, internalError(ctx, d, "set categorize settings", err)
		}
	}
	if on := in.Body.AfterSync; on != nil {
		if err := a.SetCategorizeAfterSync(ctx, *on); err != nil {
			return nil, internalError(ctx, d, "set categorize settings", err)
		}
	}
	return readCategorizeSettings(ctx, d, a)
}

func readCategorizeSettings(ctx context.Context, d Deps, a *store.Admin) (*categorizeSettingsOutput, error) {
	on, err := a.CategorizeAfterSync(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "get categorize settings", err)
	}
	n, err := a.CategorizeBatchSize(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "get categorize settings", err)
	}
	return &categorizeSettingsOutput{Body: CategorizeSettings{AfterSync: on, BatchSize: n}}, nil
}
