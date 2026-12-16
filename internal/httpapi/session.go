package httpapi

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
)

type sessionUser struct {
	ID          string `json:"id" doc:"Mithrandir user ID"`
	Username    string `json:"username" doc:"Plex username"`
	DisplayName string `json:"displayName" doc:"Name to show"`
	Role        string `json:"role" enum:"admin,member" doc:"Role in Mithrandir"`
}

// demoSession is what a public demo session shows besides the user.
type demoSession struct {
	ResetsAt time.Time `json:"resetsAt" doc:"When the demo starts afresh, losing every change made since it started"`
	Prompts  []string  `json:"prompts" doc:"The chat messages the demo answers, mentions written as the composer sends them; chat refuses any other"`
}

type sessionOutput struct {
	Body struct {
		User      sessionUser  `json:"user"`
		CSRFToken string       `json:"csrfToken" doc:"Send as the X-CSRF-Token header on every POST, PUT, PATCH and DELETE"`
		Demo      *demoSession `json:"demo,omitempty" doc:"Only on the public demo, where every visitor is its owner and changes it keeps the same for everyone answer 403 demo_mode"`
	}
}

type logoutOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
}

// registerSession adds the operations on the caller's own session.
func registerSession(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getSession",
		Method:      http.MethodGet,
		Path:        "/api/v1/auth/session",
		Summary:     "The signed-in user and the session's CSRF token",
		Tags:        []string{"auth"},
		Errors:      []int{http.StatusUnauthorized},
	}, d.getSession)

	huma.Register(api, huma.Operation{
		OperationID:   "logout",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/logout",
		Summary:       "End the current session and clear its cookie",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden},
	}, d.logout)
}

// getSession serves GET /api/v1/auth/session.
func (d Deps) getSession(ctx context.Context, _ *struct{}) (*sessionOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	out := &sessionOutput{}
	out.Body.User = sessionUser{ID: p.User.ID, Username: p.User.Username, DisplayName: p.User.DisplayName, Role: string(p.User.Role)}
	out.Body.CSRFToken = p.CSRFToken
	if demo := d.PublicDemo; demo != nil {
		out.Body.Demo = &demoSession{ResetsAt: demo.ResetsAt.UTC(), Prompts: slices.Clone(demo.Prompts)}
	}
	return out, nil
}

// logout serves POST /api/v1/auth/logout.
func (d Deps) logout(ctx context.Context, _ *struct{}) (*logoutOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	if err := d.Sessions.End(ctx, p); err != nil {
		return nil, internalError(ctx, d, "logout", err)
	}
	return &logoutOutput{SetCookie: d.cookiesFor(ctx).ClearedSession()}, nil
}
