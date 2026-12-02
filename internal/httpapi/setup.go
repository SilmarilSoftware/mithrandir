package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
)

type checkSetupInput struct {
	Body struct {
		Capability string `json:"capability" maxLength:"128" doc:"The capability from the setup link's URL fragment"`
	}
}

type checkSetupOutput struct {
	Body struct {
		ExpiresAt time.Time `json:"expiresAt" doc:"When the setup link stops working"`
	}
}

// registerSetup adds the setup-link check. The capability goes in the body,
// never the URL, so it stays out of access logs. Every invalid link, whatever
// the reason, is a 404.
func registerSetup(api huma.API, d Deps, limits *publicLimits) {
	huma.Register(api, huma.Operation{
		OperationID: "checkSetupLink",
		Method:      http.MethodPost,
		Path:        "/api/v1/setup/check",
		Summary:     "Check that a setup link can still be claimed",
		Tags:        []string{"setup"},
		Errors:      []int{http.StatusNotFound, http.StatusTooManyRequests},
		Middlewares: limits.middlewares(api, func(l *publicLimits) *limiter { return l.poll }),
	}, func(ctx context.Context, in *checkSetupInput) (*checkSetupOutput, error) {
		exp, err := d.Setup.Check(ctx, in.Body.Capability)
		if errors.Is(err, auth.ErrInvalidSetupLink) {
			return nil, huma.Error404NotFound("setup link is invalid or expired")
		}
		if err != nil {
			d.Logger.ErrorContext(ctx, "check setup link", "err", err)
			return nil, huma.Error500InternalServerError("internal error")
		}
		out := &checkSetupOutput{}
		out.Body.ExpiresAt = exp.UTC()
		return out, nil
	})
}

type addressStatusInput struct {
	Origin string `query:"origin" maxLength:"2048" doc:"The page's own origin (window.location.origin). When given, the answer is whether sign-in from it passes the origin check, which still holds behind a proxy that rewrites Host"`
}

type addressStatusOutput struct {
	Body struct {
		AddressKnown bool `json:"addressKnown" doc:"Whether this address can sign in: false when it is not one of the instance's addresses, so an admin must add it"`
	}
}

// registerAddressStatus adds the public check the sign-in page makes before
// offering to sign in.
func registerAddressStatus(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getAddressStatus",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/address",
		Summary:     "Whether this address can sign in",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, in *addressStatusInput) (*addressStatusOutput, error) {
		out := &addressStatusOutput{}
		if in.Origin == "" {
			out.Body.AddressKnown = d.Addresses.Known(requestHost(ctx))
			return out, nil
		}
		all := d.Addresses.All()
		out.Body.AddressKnown = len(all) == 0 || slices.Contains(all, auth.Origin(in.Origin))
		return out, nil
	})
}
