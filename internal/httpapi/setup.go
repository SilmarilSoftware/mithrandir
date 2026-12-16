package httpapi

import (
	"context"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
)

type setupStatusOutput struct {
	Body struct {
		Claimed       bool `json:"claimed" doc:"Whether anyone has set up Mithrandir yet. Until someone has, the first Plex server owner to sign in becomes the admin"`
		ClaimableHere bool `json:"claimableHere" doc:"Whether signing in at this address can set Mithrandir up: false once it is set up, and before then at a public name, where the first admin cannot set it up (open it at its IP address or home network name instead)"`
		PublicDemo    bool `json:"publicDemo" doc:"Whether this is the public demo, where POST /api/v1/auth/demo signs a visitor in with no Plex account"`
	}
}

// registerSetup adds the public check the sign-in page makes to say whether
// signing in sets Mithrandir up.
func registerSetup(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getSetupStatus",
		Method:      http.MethodGet,
		Path:        "/api/v1/setup",
		Summary:     "Whether Mithrandir is set up, and whether this address can set it up",
		Tags:        []string{"setup"},
	}, d.getSetupStatus)
}

// getSetupStatus serves GET /api/v1/setup.
func (d Deps) getSetupStatus(ctx context.Context, _ *struct{}) (*setupStatusOutput, error) {
	claimed, here, err := d.PlexSignIn.SetupStatus(ctx, requestHost(ctx))
	if err != nil {
		d.Logger.ErrorContext(ctx, "setup status", "err", err)
		return nil, huma.Error500InternalServerError("internal error")
	}
	out := &setupStatusOutput{}
	out.Body.Claimed, out.Body.ClaimableHere = claimed, here
	out.Body.PublicDemo = d.PublicDemo != nil
	return out, nil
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
	}, d.getAddressStatus)
}

// getAddressStatus serves GET /api/v1/auth/address.
func (d Deps) getAddressStatus(ctx context.Context, in *addressStatusInput) (*addressStatusOutput, error) {
	out := &addressStatusOutput{}
	if in.Origin == "" {
		out.Body.AddressKnown = d.Addresses.Known(requestHost(ctx))
		return out, nil
	}
	all := d.Addresses.All()
	out.Body.AddressKnown = len(all) == 0 || slices.Contains(all, auth.Origin(in.Origin))
	return out, nil
}
