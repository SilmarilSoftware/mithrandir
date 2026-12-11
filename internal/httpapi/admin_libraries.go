package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type setLibraryEnabledInput struct {
	ID   string `path:"id" maxLength:"64"`
	Body struct {
		Enabled bool `json:"enabled" doc:"Whether Mithrandir organises the library: syncs, indexes and auto-categorizes it"`
	}
}

type libraryOutput struct {
	Body Library
}

// registerAdminLibraries adds library selection: the admin lists their
// libraries and turns each on or off. Sync, indexing and auto-categorize
// skip a library that is off.
func registerAdminLibraries(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	huma.Register(api, huma.Operation{
		OperationID: "listAdminLibraries", Method: http.MethodGet, Path: "/api/v1/admin/libraries",
		Summary: "The admin's libraries on their connected servers, each on or off", Tags: tags, Errors: errs,
	}, d.listAdminLibraries)

	huma.Register(api, huma.Operation{
		OperationID: "setLibraryEnabled", Method: http.MethodPut, Path: "/api/v1/admin/libraries/{id}",
		Summary:     "Turn one of the admin's libraries on or off",
		Description: "Turning a library on queues a sync of its server, unless one is already queued. A sync already running may have passed the point where it picks up libraries turned on, so another is queued behind it.",
		Tags:        tags, Errors: errs,
	}, d.setLibraryEnabled)
}

// listAdminLibraries serves GET /api/v1/admin/libraries.
func (d Deps) listAdminLibraries(ctx context.Context, _ *struct{}) (*librariesOutput, error) {
	if _, err := adminScope(ctx); err != nil {
		return nil, scopeError(ctx, d, err)
	}
	p, _ := auth.PrincipalFrom(ctx)
	out, err := listLibraries(ctx, p.Tenant)
	if err != nil {
		return nil, internalError(ctx, d, "list admin libraries", err)
	}
	return out, nil
}

// setLibraryEnabled serves PUT /api/v1/admin/libraries/{id}.
func (d Deps) setLibraryEnabled(ctx context.Context, in *setLibraryEnabledInput) (*libraryOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	p, _ := auth.PrincipalFrom(ctx)
	lib, err := p.Tenant.Library(ctx, in.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("no such library")
	}
	if err != nil {
		return nil, internalError(ctx, d, "get library", err)
	}
	switch err := a.SetLibraryEnabled(ctx, in.ID, in.Body.Enabled); {
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such library")
	case err != nil:
		return nil, internalError(ctx, d, "set library enabled", err)
	}
	if in.Body.Enabled && !lib.Enabled {
		if _, _, err := d.Catalog.StartSyncForLibraryOn(ctx, p.Tenant, lib.ConnectionID); err != nil {
			return nil, internalError(ctx, d, "start sync after turning a library on", err)
		}
	}
	all, err := listLibraries(ctx, p.Tenant)
	if err != nil {
		return nil, internalError(ctx, d, "list libraries", err)
	}
	for _, l := range all.Body.Libraries {
		if l.ID == in.ID {
			return &libraryOutput{Body: l}, nil
		}
	}
	return nil, huma.Error404NotFound("no such library")
}
