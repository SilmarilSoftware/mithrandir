package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type agentToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name" doc:"Where the token is used, such as Claude Code on a laptop"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty" doc:"When an agent last used it, to the minute; absent until first use"`
}

type agentTokensOutput struct {
	Body struct {
		Tokens []agentToken `json:"tokens" doc:"Newest first"`
	}
}

type newAgentTokenInput struct {
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"80" pattern:"\\S" doc:"Where the token will be used"`
	}
}

type newAgentTokenOutput struct {
	Body struct {
		Token      string     `json:"token" doc:"The token itself. It is shown only here, once: Mithrandir keeps only its hash."`
		AgentToken agentToken `json:"agentToken"`
	}
}

type agentTokenIDInput struct {
	ID string `path:"id" maxLength:"64"`
}

// registerAgentTokens adds the signed-in person's agent tokens, which let an
// MCP client act as them. Everyone manages only their own.
func registerAgentTokens(api huma.API, d Deps) {
	tags := []string{"agent tokens"}
	huma.Register(api, huma.Operation{
		OperationID: "listAgentTokens", Method: http.MethodGet, Path: "/api/v1/agent-tokens",
		Summary: "Your agent tokens", Tags: tags,
		Errors: []int{http.StatusUnauthorized},
	}, d.listAgentTokens)
	huma.Register(api, huma.Operation{
		OperationID: "createAgentToken", Method: http.MethodPost, Path: "/api/v1/agent-tokens",
		Summary: "Make an agent token", Tags: tags, DefaultStatus: http.StatusCreated,
		Description: "Answers 201 with the token, which is shown only this once. " +
			"409 when you already hold " + strconv.Itoa(store.MaxAgentTokens) + " tokens.",
		Errors: []int{http.StatusUnauthorized, http.StatusConflict},
	}, d.createAgentToken)
	huma.Register(api, huma.Operation{
		OperationID: "revokeAgentToken", Method: http.MethodDelete, Path: "/api/v1/agent-tokens/{id}",
		Summary: "Revoke an agent token", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "Agents using it stop working at once.",
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, d.revokeAgentToken)
}

// listAgentTokens serves GET /api/v1/agent-tokens.
func (d Deps) listAgentTokens(ctx context.Context, _ *struct{}) (*agentTokensOutput, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return nil, err
	}
	list, err := p.Tenant.AgentTokens(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list agent tokens", err)
	}
	out := &agentTokensOutput{}
	out.Body.Tokens = make([]agentToken, 0, len(list))
	for _, at := range list {
		out.Body.Tokens = append(out.Body.Tokens, agentTokenOf(at))
	}
	return out, nil
}

// createAgentToken serves POST /api/v1/agent-tokens.
func (d Deps) createAgentToken(ctx context.Context, in *newAgentTokenInput) (*newAgentTokenOutput, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return nil, err
	}
	made, err := d.AgentTokens.Create(ctx, p.Tenant, in.Body.Name)
	switch {
	case errors.Is(err, store.ErrTooManyAgentTokens):
		return nil, huma.Error409Conflict("you already have " + strconv.Itoa(store.MaxAgentTokens) + " agent tokens; revoke one first")
	case err != nil:
		return nil, internalError(ctx, d, "create agent token", err)
	}
	out := &newAgentTokenOutput{}
	out.Body.Token, out.Body.AgentToken = made.Token, agentTokenOf(made.AgentToken)
	return out, nil
}

// revokeAgentToken serves DELETE /api/v1/agent-tokens/{id}.
func (d Deps) revokeAgentToken(ctx context.Context, in *agentTokenIDInput) (*struct{}, error) {
	p, err := principalOf(ctx)
	if err != nil {
		return nil, err
	}
	switch err := p.Tenant.DeleteAgentToken(ctx, in.ID); {
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such agent token")
	case err != nil:
		return nil, internalError(ctx, d, "revoke agent token", err)
	}
	return nil, nil
}

// principalOf returns the signed-in principal, which the route group puts in
// every request.
func principalOf(ctx context.Context) (auth.Principal, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return p, huma.Error401Unauthorized("sign in to continue")
	}
	return p, nil
}

func agentTokenOf(at store.AgentToken) agentToken {
	out := agentToken{ID: at.ID, Name: at.Name, CreatedAt: at.CreatedAt}
	if !at.LastUsedAt.IsZero() {
		out.LastUsedAt = &at.LastUsedAt
	}
	return out
}
