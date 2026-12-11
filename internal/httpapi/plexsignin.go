package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/errcode"
)

type startSignInInput struct {
	Body struct {
		Kind       string `json:"kind" enum:"login,member" doc:"login for an existing user, or for the first Plex server owner to sign in before Mithrandir is set up, who becomes the admin; member to claim an invitation"`
		Capability string `json:"capability,omitempty" maxLength:"128" doc:"The invitation link's capability, from its URL fragment; required for member"`
		ReturnTo   string `json:"returnTo,omitempty" maxLength:"512" doc:"Path on this site to open after sign-in; defaults to /"`
	}
}

type startSignInOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
	Body      struct {
		AuthURL   string    `json:"authUrl" doc:"Open this plex.tv page so the person can approve the sign-in"`
		ExpiresAt time.Time `json:"expiresAt" doc:"When the sign-in stops waiting for approval"`
	}
}

// pollSignInInput reads the state from whichever cookie name this address
// uses: the __Host- one when it is HTTPS, the plain one otherwise. Origin
// already passed the origin check; claiming the instance stores it.
type pollSignInInput struct {
	State      string `cookie:"__Host-mithrandir_signin" doc:"Set by the start operation when the address is HTTPS"`
	PlainState string `cookie:"mithrandir_signin" doc:"Set by the start operation when the address is not HTTPS"`
	Origin     string `header:"Origin" doc:"Sent by the browser; claiming the instance stores it as the first address"`
}

type pollSignInOutput struct {
	Status    int
	SetCookie []http.Cookie `header:"Set-Cookie"`
	Body      struct {
		Status   string `json:"status" enum:"pending,signedIn" doc:"pending until the person approves the PIN on plex.tv"`
		ReturnTo string `json:"returnTo,omitempty" doc:"Where to go once signed in"`
	}
}

// registerPlexSignIn adds the Plex PIN sign-in. Both operations are public
// and unsafe, so the exact-origin check applies. The flow's state lives in
// an HttpOnly cookie, so only the browser that started a sign-in can finish
// it.
func registerPlexSignIn(api huma.API, d Deps, limits *publicLimits) {
	huma.Register(api, huma.Operation{
		OperationID:   "startPlexSignIn",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/plex/start",
		Summary:       "Start signing in with a Plex PIN",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusTooManyRequests, http.StatusBadGateway},
		Middlewares:   limits.middlewares(api, func(l *publicLimits) *limiter { return l.start }),
	}, d.startPlexSignIn)

	huma.Register(api, huma.Operation{
		OperationID: "pollPlexSignIn",
		Method:      http.MethodPost,
		Path:        "/api/v1/auth/plex/poll",
		Summary:     "Check a Plex sign-in, and finish it once the PIN is approved",
		Description: "Answers 202 while the person has not approved the PIN yet. On 200 the session cookie is set. Before Mithrandir is set up, a login by a Plex account that owns a Plex server makes it the admin; any other account gets 403 server_owner_required, and a page at a public name 403 setup_address_required.",
		Tags:        []string{"auth"},
		Errors:      []int{http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests, http.StatusBadGateway},
		Middlewares: limits.middlewares(api, func(l *publicLimits) *limiter { return l.poll }),
	}, d.pollPlexSignIn)
}

// startPlexSignIn serves POST /api/v1/auth/plex/start.
func (d Deps) startPlexSignIn(ctx context.Context, in *startSignInInput) (*startSignInOutput, error) {
	if err := signInCap(ctx, d); err != nil {
		return nil, err
	}
	pending, err := d.PlexSignIn.Start(ctx, auth.SignInRequest{
		Kind: in.Body.Kind, Capability: in.Body.Capability, ReturnTo: in.Body.ReturnTo,
	})
	switch {
	case errors.Is(err, auth.ErrInvalidInvitation):
		return nil, huma.Error404NotFound("the link is invalid or expired")
	case errors.Is(err, auth.ErrInvalidReturnTo):
		return nil, huma.Error422UnprocessableEntity(err.Error())
	case err != nil:
		d.Logger.ErrorContext(ctx, "start plex sign-in", "err", err)
		return nil, huma.Error502BadGateway("could not reach Plex")
	}
	out := &startSignInOutput{SetCookie: *d.cookiesFor(ctx).SignIn(pending.State, pending.ExpiresAt)}
	out.Body.AuthURL, out.Body.ExpiresAt = pending.AuthURL, pending.ExpiresAt.UTC()
	return out, nil
}

// pollPlexSignIn serves POST /api/v1/auth/plex/poll.
func (d Deps) pollPlexSignIn(ctx context.Context, in *pollSignInInput) (*pollSignInOutput, error) {
	done, err := d.PlexSignIn.Poll(ctx, d.cookiesFor(ctx).SignInState(in.State, in.PlainState), in.Origin)
	switch {
	case errors.Is(err, auth.ErrNoSignIn), errors.Is(err, auth.ErrInvalidInvitation):
		return nil, withClearedSignIn(ctx, d, huma.Error404NotFound("sign-in expired or was refused; start again"))
	case errors.Is(err, auth.ErrNotAllowed):
		return nil, withClearedSignIn(ctx, d, huma.Error403Forbidden("this Plex account has no access here; ask an admin for an invitation"))
	case errors.Is(err, auth.ErrNotServerOwner):
		return nil, withClearedSignIn(ctx, d, huma.Error403Forbidden(errcode.New(errcode.ServerOwnerRequired, "to set up Mithrandir, sign in with the Plex account that owns your Plex server").Error()))
	case errors.Is(err, auth.ErrSetupAddress):
		return nil, withClearedSignIn(ctx, d, huma.Error403Forbidden(errcode.New(errcode.SetupAddressRequired, "set up Mithrandir from its IP address or home network name, then add this address in Settings > Network").Error()))
	case err != nil:
		d.Logger.ErrorContext(ctx, "poll plex sign-in", "err", err)
		return nil, huma.Error502BadGateway("could not finish signing in with Plex")
	}
	out := &pollSignInOutput{Status: http.StatusAccepted}
	out.Body.Status = "pending"
	if done != nil {
		out.Status = http.StatusOK
		// Claiming the instance may have just stored this address, so
		// pick the cookies again.
		out.SetCookie = d.cookiesFor(ctx).SignedIn(done.Session.Token, done.Session.Session.AbsoluteExpiresAt)
		out.Body.Status, out.Body.ReturnTo = "signedIn", done.ReturnTo
	}
	return out, nil
}

// signInCap refuses a new sign-in while maxLiveSignIns are already waiting
// for approval.
func signInCap(ctx context.Context, d Deps) error {
	if d.Limits == nil || d.Limits.LiveSignIns == nil {
		return nil
	}
	n, err := d.Limits.LiveSignIns(ctx)
	if err != nil {
		d.Logger.ErrorContext(ctx, "count live sign-ins", "err", err)
		return huma.Error500InternalServerError("internal error")
	}
	if n >= maxLiveSignIns {
		d.Logger.WarnContext(ctx, "sign-in refused: too many sign-ins waiting for approval", "live", n)
		return huma.ErrorWithHeaders(huma.NewError(http.StatusTooManyRequests, "too many sign-ins are waiting; try again in a few minutes"),
			http.Header{"Retry-After": {"60"}})
	}
	return nil
}

// withClearedSignIn adds a header that removes the sign-in cookie to an
// error that ends the sign-in.
func withClearedSignIn(ctx context.Context, d Deps, err huma.StatusError) error {
	return huma.ErrorWithHeaders(err, d.cookiesFor(ctx).ClearedSignInHeader())
}
