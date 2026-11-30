package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// CategorizeSettings are the instance's auto-categorize settings.
type CategorizeSettings struct {
	AfterSync bool `json:"afterSync" doc:"Whether each sync looks for new collections in every library that is on, on its own. Off by default: nothing categorizes until a person asks"`
}

type categorizeSettingsOutput struct {
	Body CategorizeSettings
}

type setCategorizeSettingsInput struct {
	Body CategorizeSettings
}

// registerAdminCategorize adds the instance's auto-categorize settings.
func registerAdminCategorize(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	huma.Register(api, huma.Operation{
		OperationID: "getCategorizeSettings", Method: http.MethodGet, Path: "/api/v1/admin/categorize-settings",
		Summary: "The instance's auto-categorize settings", Tags: tags, Errors: errs,
	}, func(ctx context.Context, _ *struct{}) (*categorizeSettingsOutput, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		on, err := a.CategorizeAfterSync(ctx)
		if err != nil {
			return nil, internalError(ctx, d, "get categorize settings", err)
		}
		return &categorizeSettingsOutput{Body: CategorizeSettings{AfterSync: on}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setCategorizeSettings", Method: http.MethodPut, Path: "/api/v1/admin/categorize-settings",
		Summary: "Change the instance's auto-categorize settings", Tags: tags, Errors: errs,
	}, func(ctx context.Context, in *setCategorizeSettingsInput) (*categorizeSettingsOutput, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		if err := a.SetCategorizeAfterSync(ctx, in.Body.AfterSync); err != nil {
			return nil, internalError(ctx, d, "set categorize settings", err)
		}
		return &categorizeSettingsOutput{Body: in.Body}, nil
	})
}
