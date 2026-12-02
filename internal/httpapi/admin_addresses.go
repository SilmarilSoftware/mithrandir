package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/config"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// InstanceAddress is an origin Mithrandir is reached at.
type InstanceAddress struct {
	Origin string `json:"origin" example:"https://mithrandir.example.com" doc:"Scheme, host and port, as a browser sends it in Origin"`
}

type addressesOutput struct {
	Body struct {
		Addresses []InstanceAddress `json:"addresses" doc:"Oldest first"`
		// LockedByEnvironment means MITHRANDIR_SERVER_PUBLIC_URL is set: it
		// is the only address and the list cannot change here.
		LockedByEnvironment bool `json:"lockedByEnvironment" doc:"Whether MITHRANDIR_SERVER_PUBLIC_URL sets the only address, so the list cannot be changed"`
	}
}

type addAddressInput struct {
	Body struct {
		Origin string `json:"origin" maxLength:"2048" doc:"The address, such as https://mithrandir.example.com; a trailing slash and a default port are dropped"`
	}
}

type removeAddressInput struct {
	Origin        string `query:"origin" required:"true" maxLength:"2048" doc:"The address to remove"`
	RequestOrigin string `header:"Origin" doc:"The address this request came from, which cannot be removed"`
}

const lockedByEnvironment = "addresses are set by MITHRANDIR_SERVER_PUBLIC_URL; change or unset it and restart"

// registerAdminAddresses adds Settings > Network's addresses: the origins
// an unsafe request may come from, which an admin lists, adds and removes
// with no restart (ADR 0022).
func registerAdminAddresses(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	locked := d.PublicOrigin != ""

	list := func(ctx context.Context, a *store.Admin) (*addressesOutput, error) {
		out := &addressesOutput{}
		out.Body.Addresses = []InstanceAddress{}
		if locked {
			out.Body.LockedByEnvironment = true
			out.Body.Addresses = append(out.Body.Addresses, InstanceAddress{Origin: d.PublicOrigin})
			return out, nil
		}
		all, err := a.InstanceAddresses(ctx)
		if err != nil {
			return nil, internalError(ctx, d, "list addresses", err)
		}
		for _, o := range all {
			out.Body.Addresses = append(out.Body.Addresses, InstanceAddress{Origin: o})
		}
		return out, nil
	}
	refresh := func(ctx context.Context, a *store.Admin) (*addressesOutput, error) {
		if err := d.Addresses.Refresh(ctx); err != nil {
			return nil, internalError(ctx, d, "refresh addresses", err)
		}
		return list(ctx, a)
	}

	huma.Register(api, huma.Operation{
		OperationID: "listAddresses", Method: http.MethodGet, Path: "/api/v1/admin/addresses",
		Summary: "The addresses Mithrandir is reached at", Tags: tags, Errors: errs,
	}, func(ctx context.Context, _ *struct{}) (*addressesOutput, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		return list(ctx, a)
	})

	huma.Register(api, huma.Operation{
		OperationID: "addAddress", Method: http.MethodPost, Path: "/api/v1/admin/addresses",
		Summary:     "Add an address Mithrandir is reached at",
		Description: "The address follows the public URL's rule. Adding one already listed keeps it. Sign-in works there at once.",
		Tags:        tags, Errors: append(errs, http.StatusConflict, http.StatusUnprocessableEntity),
	}, func(ctx context.Context, in *addAddressInput) (*addressesOutput, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		if locked {
			return nil, huma.Error409Conflict(lockedByEnvironment)
		}
		if err := config.ValidateAddress(in.Body.Origin); err != nil {
			return nil, huma.Error422UnprocessableEntity("the address " + err.Error())
		}
		switch err := a.AddInstanceAddress(ctx, auth.Origin(in.Body.Origin)); {
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("")
		case err != nil:
			return nil, internalError(ctx, d, "add address", err)
		}
		return refresh(ctx, a)
	})

	huma.Register(api, huma.Operation{
		OperationID: "removeAddress", Method: http.MethodDelete, Path: "/api/v1/admin/addresses",
		Summary:     "Remove an address Mithrandir is reached at",
		Description: "The address this request came from, and the last address, cannot be removed (409).",
		Tags:        tags, Errors: append(errs, http.StatusConflict),
	}, func(ctx context.Context, in *removeAddressInput) (*addressesOutput, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		if locked {
			return nil, huma.Error409Conflict(lockedByEnvironment)
		}
		origin := auth.Origin(in.Origin)
		if origin == "" {
			return nil, huma.Error404NotFound("no such address")
		}
		if origin == auth.Origin(in.RequestOrigin) {
			return nil, huma.Error409Conflict("you are using this address; open Mithrandir at another address to remove it")
		}
		switch err := a.RemoveInstanceAddress(ctx, origin); {
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such address")
		case errors.Is(err, store.ErrLastAddress):
			return nil, huma.Error409Conflict("the last address cannot be removed; add another first")
		case err != nil:
			return nil, internalError(ctx, d, "remove address", err)
		}
		return refresh(ctx, a)
	})
}
