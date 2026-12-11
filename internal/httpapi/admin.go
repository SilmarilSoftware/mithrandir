package httpapi

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// InvitationTTL is how long a member invitation link stays claimable.
const InvitationTTL = 24 * time.Hour

// invitationCapabilityBytes is the size of an invitation capability before
// encoding.
const invitationCapabilityBytes = 32

type adminUser struct {
	ID          string     `json:"id"`
	Username    string     `json:"username" doc:"Plex username"`
	DisplayName string     `json:"displayName"`
	Role        string     `json:"role" enum:"admin,member"`
	Status      string     `json:"status" enum:"active,disabled"`
	LastLoginAt *time.Time `json:"lastLoginAt" doc:"Last sign-in, or null if never"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type usersOutput struct {
	Body struct {
		Users []adminUser `json:"users"`
	}
}

type userInput struct {
	ID string `path:"id" maxLength:"64"`
}

type invitation struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type invitationsOutput struct {
	Body struct {
		Invitations []invitation `json:"invitations"`
	}
}

type newInvitationOutput struct {
	Body struct {
		ID        string    `json:"id"`
		ExpiresAt time.Time `json:"expiresAt"`
		Path      string    `json:"path" example:"/invite#abc" doc:"The invitation link's path, with its capability in the fragment. Shown once: only its hash is stored."`
	}
}

type invitationInput struct {
	ID string `path:"id" maxLength:"64"`
}

// registerAdmin adds the instance admin's user and invitation management.
func registerAdmin(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}

	huma.Register(api, huma.Operation{
		OperationID: "listUsers", Method: http.MethodGet, Path: "/api/v1/admin/users",
		Summary: "Every user, active or disabled", Tags: tags, Errors: errs,
	}, d.listUsers)

	userChange := func(id, summary, method, path string, change func(*store.Admin, context.Context, string) error) {
		huma.Register(api, huma.Operation{
			OperationID: id, Method: method, Path: path, Summary: summary, Tags: tags,
			DefaultStatus: http.StatusNoContent, Errors: append(errs, http.StatusConflict),
		}, func(ctx context.Context, in *userInput) (*struct{}, error) {
			a, err := adminScope(ctx)
			if err != nil {
				return nil, scopeError(ctx, d, err)
			}
			switch err := change(a, ctx, in.ID); {
			case errors.Is(err, store.ErrNotFound):
				return nil, huma.Error404NotFound("no such user")
			case errors.Is(err, store.ErrSelf):
				return nil, huma.Error409Conflict("you cannot disable or remove yourself")
			case errors.Is(err, store.ErrLastAdmin):
				return nil, huma.Error409Conflict("the last admin cannot be disabled or removed")
			case err != nil:
				return nil, internalError(ctx, d, id, err)
			}
			return nil, nil
		})
	}
	userChange("disableUser", "Disable a user and end their sessions", http.MethodPost, "/api/v1/admin/users/{id}/disable", (*store.Admin).DisableUser)
	userChange("purgeUser", "Delete a user and everything they own", http.MethodDelete, "/api/v1/admin/users/{id}", (*store.Admin).PurgeUser)

	huma.Register(api, huma.Operation{
		OperationID: "listInvitations", Method: http.MethodGet, Path: "/api/v1/admin/invitations",
		Summary: "Member invitations that can still be claimed", Tags: tags, Errors: errs,
	}, d.listInvitations)

	huma.Register(api, huma.Operation{
		OperationID: "createInvitation", Method: http.MethodPost, Path: "/api/v1/admin/invitations",
		Summary: "Create a 24-hour member invitation link", Tags: tags, Errors: errs,
		DefaultStatus: http.StatusCreated,
	}, d.createInvitation)

	huma.Register(api, huma.Operation{
		OperationID: "revokeInvitation", Method: http.MethodDelete, Path: "/api/v1/admin/invitations/{id}",
		Summary: "Revoke an open member invitation", Tags: tags, Errors: errs,
		DefaultStatus: http.StatusNoContent,
	}, d.revokeInvitation)
}

// createInvitation serves POST /api/v1/admin/invitations.
func (d Deps) createInvitation(ctx context.Context, _ *struct{}) (*newInvitationOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	b := make([]byte, invitationCapabilityBytes)
	if _, err := io.ReadFull(d.Random, b); err != nil {
		return nil, internalError(ctx, d, "create invitation", fmt.Errorf("read capability: %w", err))
	}
	capability := base64.RawURLEncoding.EncodeToString(b)
	inv, err := a.CreateInvitation(ctx, auth.HashCapability(capability), d.Clock().Add(InvitationTTL))
	if err != nil {
		return nil, internalError(ctx, d, "create invitation", err)
	}
	out := &newInvitationOutput{}
	out.Body.ID, out.Body.ExpiresAt = inv.ID, inv.ExpiresAt
	out.Body.Path = "/invite#" + capability
	return out, nil
}

// listUsers serves GET /api/v1/admin/users.
func (d Deps) listUsers(ctx context.Context, _ *struct{}) (*usersOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	users, err := a.Users(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list users", err)
	}
	out := &usersOutput{}
	out.Body.Users = make([]adminUser, 0, len(users))
	for _, u := range users {
		au := adminUser{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, Role: string(u.Role), Status: "active", CreatedAt: u.CreatedAt}
		if u.Disabled {
			au.Status = "disabled"
		}
		if !u.LastLoginAt.IsZero() {
			au.LastLoginAt = &u.LastLoginAt
		}
		out.Body.Users = append(out.Body.Users, au)
	}
	return out, nil
}

// listInvitations serves GET /api/v1/admin/invitations.
func (d Deps) listInvitations(ctx context.Context, _ *struct{}) (*invitationsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	invs, err := a.OpenInvitations(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list invitations", err)
	}
	out := &invitationsOutput{}
	out.Body.Invitations = make([]invitation, 0, len(invs))
	for _, inv := range invs {
		out.Body.Invitations = append(out.Body.Invitations, invitation{ID: inv.ID, ExpiresAt: inv.ExpiresAt})
	}
	return out, nil
}

// revokeInvitation serves DELETE /api/v1/admin/invitations/{id}.
func (d Deps) revokeInvitation(ctx context.Context, in *invitationInput) (*struct{}, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	switch err := a.RevokeInvitation(ctx, in.ID); {
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such open invitation")
	case err != nil:
		return nil, internalError(ctx, d, "revoke invitation", err)
	}
	return nil, nil
}

// adminScope returns the signed-in admin's store scope. Anyone else gets
// 404, as the admin route group already answers.
func adminScope(ctx context.Context) (*store.Admin, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	a, err := p.Tenant.Admin(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("")
	}
	return a, err
}

// scopeError passes on adminScope's HTTP errors and logs any other as 500.
func scopeError(ctx context.Context, d Deps, err error) error {
	var se huma.StatusError
	if errors.As(err, &se) {
		return err
	}
	return internalError(ctx, d, "admin scope", err)
}

func internalError(ctx context.Context, d Deps, op string, err error) error {
	d.Logger.ErrorContext(ctx, op, "err", err)
	return huma.Error500InternalServerError("")
}
