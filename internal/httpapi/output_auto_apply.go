package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type autoApplyInput struct {
	ID       string `path:"id" maxLength:"64"`
	OutputID string `path:"outputId" maxLength:"64"`
	Body     struct {
		Enabled bool `json:"enabled" doc:"Turn the rule on or off"`
	}
}

// registerOutputAutoApply adds turning a managed collection's auto-apply
// rule on or off. Turning it on is the explicit action that lets Mithrandir
// add single new films that fit to that collection (ADR 0020). Nothing is
// written to Plex here.
func registerOutputAutoApply(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "setOutputAutoApply",
		Method:      http.MethodPut,
		Path:        "/api/v1/libraries/{id}/outputs/{outputId}/auto-apply",
		Summary:     "Turn a managed collection's auto-apply rule on or off: whether new films that fit are added to it automatically",
		Description: "Nothing is written to Plex. 409 server_owner_required unless Plex reports the user as the server owner; a playlist, a foreign output or one in another library is 404.",
		Tags:        []string{"outputs"},
		Errors: []int{
			http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusBadGateway,
		},
	}, func(ctx context.Context, in *autoApplyInput) (*outputOutput, error) {
		p, conn, err := libraryAccess(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		o, err := p.Tenant.ManagedOutput(ctx, in.OutputID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			d.Logger.ErrorContext(ctx, "get managed output", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		if err != nil || o.LibraryID != in.ID || o.Kind != string(proposals.TargetCollection) {
			return nil, huma.Error404NotFound("no such collection")
		}
		if conn.Role != store.PlexRoleOwner {
			return nil, huma.Error409Conflict(outputs.ErrServerOwnerRequired.Error())
		}
		o, err = p.Tenant.SetAutoApply(ctx, o.ID, in.Body.Enabled)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("no such collection")
		}
		if err != nil {
			d.Logger.ErrorContext(ctx, "set auto-apply", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		detail, err := outputDetailOf(ctx, p.Tenant, o, conn)
		if err != nil {
			d.Logger.ErrorContext(ctx, "managed output detail", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		return &outputOutput{Body: detail}, nil
	})
}
