package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/errcode"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// AdoptableOutput is a collection or playlist made in Plex that the user
// could adopt. It is exported so that rows embedding it list its fields in
// the OpenAPI document.
type AdoptableOutput struct {
	Kind      string       `json:"kind" enum:"collection,playlist"`
	RatingKey string       `json:"ratingKey" doc:"Its Plex rating key, to pass when adopting it"`
	Title     string       `json:"title"`
	ItemCount int          `json:"itemCount" doc:"How many of the library's films the last sync saw in it"`
	Posters   []posterItem `json:"posters" doc:"Its first four films, in order, for a poster stack"`
}

type listAdoptableOutput struct {
	Body struct {
		Adoptable []AdoptableOutput `json:"adoptable" doc:"Collections first (server owner only), then playlists, each by title"`
	}
}

type adoptOutputInput struct {
	ID   string `path:"id" maxLength:"64"`
	Body struct {
		Kind      string `json:"kind" enum:"collection,playlist"`
		RatingKey string `json:"ratingKey" minLength:"1" maxLength:"64"`
	}
}

type adoptOutputOutput struct {
	Body OutputSummary
}

// registerOutputAdopt adds adopting existing Plex collections and playlists
// as managed outputs. Listing reads only the library's mirror of Plex;
// adopting reads the target in Plex once and never writes to it.
func registerOutputAdopt(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listAdoptableOutputs",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries/{id}/outputs/adoptable",
		Summary:     "Existing Plex collections and the user's own playlists in a library that Mithrandir could manage",
		Description: "As the library's last sync saw them. The server owner sees collections and their own playlists; a shared user sees their playlists. A playlist holding films of more than one library is left out.",
		Tags:        []string{"outputs"},
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, d.listAdoptableOutputs)

	huma.Register(api, huma.Operation{
		OperationID:   "adoptOutput",
		Method:        http.MethodPost,
		Path:          "/api/v1/libraries/{id}/outputs",
		Summary:       "Adopt an existing Plex collection or one of the user's own playlists: record the films Plex holds in it now as a managed output",
		Description:   "Nothing is written to Plex. 409 server_owner_required for a collection unless Plex reports the user as the server owner, or when it is already managed; 422 when Plex holds something that is not a film of this library (sync the library first; a playlist mixing libraries cannot be adopted).",
		Tags:          []string{"outputs"},
		DefaultStatus: http.StatusCreated,
		Errors: []int{
			http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict,
			http.StatusUnprocessableEntity, http.StatusBadGateway,
		},
	}, d.adoptOutput)
}

// listAdoptableOutputs serves GET /api/v1/libraries/{id}/outputs/adoptable.
func (d Deps) listAdoptableOutputs(ctx context.Context, in *libraryIDInput) (*listAdoptableOutput, error) {
	p, conn, err := libraryAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	list, err := p.Tenant.AdoptableOutputs(ctx, in.ID, conn.Role == store.PlexRoleOwner)
	if err != nil {
		return nil, internalError(ctx, d, "list adoptable outputs", err)
	}
	out := &listAdoptableOutput{}
	out.Body.Adoptable = make([]AdoptableOutput, 0, len(list))
	for _, a := range list {
		out.Body.Adoptable = append(out.Body.Adoptable, toAdoptableOutput(a))
	}
	return out, nil
}

// adoptOutput serves POST /api/v1/libraries/{id}/outputs.
func (d Deps) adoptOutput(ctx context.Context, in *adoptOutputInput) (*adoptOutputOutput, error) {
	p, conn, err := libraryAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	o, err := d.Outputs.Adopt(ctx, p.Tenant, in.ID, in.Body.Kind, in.Body.RatingKey)
	switch {
	case errors.Is(err, outputs.ErrServerOwnerRequired):
		return nil, huma.Error409Conflict(errcode.Message(err))
	case errors.Is(err, store.ErrAlreadyManaged):
		return nil, huma.Error409Conflict("Mithrandir already manages this " + in.Body.Kind)
	case errors.Is(err, store.ErrUnknownItem):
		return nil, huma.Error422UnprocessableEntity("Plex holds something in this " + in.Body.Kind +
			" that is not a movie or show of this library; sync the library and try again (a playlist that mixes libraries cannot be adopted)")
	case errors.Is(err, outputs.ErrNotAdoptable), errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such collection or playlist to adopt")
	case errors.Is(err, outputs.ErrPlexRead), errors.Is(err, connections.ErrCheckFailed):
		d.Logger.WarnContext(ctx, "adopt output", "err", err)
		return nil, huma.Error502BadGateway("could not read it in Plex; try again")
	case err != nil:
		return nil, internalError(ctx, d, "adopt output", err)
	}
	items, err := p.Tenant.ManagedOutputItems(ctx, o.ID)
	if err != nil {
		return nil, internalError(ctx, d, "list managed output items", err)
	}
	return &adoptOutputOutput{Body: toOutputSummary(o, conn, items)}, nil
}

func toAdoptableOutput(a store.Adoptable) AdoptableOutput {
	o := AdoptableOutput{
		Kind: a.Kind, RatingKey: a.RatingKey, Title: a.Title, ItemCount: len(a.Items),
		Posters: make([]posterItem, 0, min(len(a.Items), 4)),
	}
	for _, it := range a.Items[:min(len(a.Items), 4)] {
		o.Posters = append(o.Posters, posterItem{ID: it.ID, Title: it.Title})
	}
	return o
}
