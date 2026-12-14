package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type chatModelChoice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Note     string `json:"note" doc:"A short line on when to pick it; empty for none"`
	Provider string `json:"provider" doc:"The name of the provider it runs on, as the admin named it"`
	Local    bool   `json:"local" doc:"It runs on the instance's own network, so chats with it stay there"`
	Default  bool   `json:"default" doc:"New chats start on it, and it answers anyone who has not picked"`
	Picked   bool   `json:"picked" doc:"The person picked it; their messages go to it"`
}

type chatModelChoicesOutput struct {
	Body struct {
		Models []chatModelChoice `json:"models" doc:"By name. A person's messages go to the picked one, else the default."`
	}
}

type pickChatModelInput struct {
	Body struct {
		ID string `json:"id" minLength:"1" maxLength:"20" doc:"An offered chat model's ID"`
	}
}

// registerChatModelPicks lets anyone signed in see the chat models an admin
// offers and pick the one their messages go to.
func registerChatModelPicks(api huma.API, d Deps) {
	tags := []string{"chat"}
	huma.Register(api, huma.Operation{
		OperationID: "listChatModelChoices", Method: http.MethodGet, Path: "/api/v1/chat/models",
		Summary: "The chat models the person can pick", Tags: tags, Errors: []int{http.StatusUnauthorized},
	}, d.listChatModelChoices)

	huma.Register(api, huma.Operation{
		OperationID: "pickChatModel", Method: http.MethodPut, Path: "/api/v1/chat/model",
		Summary: "Pick the chat model the person's next messages go to", Tags: tags,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusUnauthorized, http.StatusNotFound},
	}, d.pickChatModel)
}

// listChatModelChoices serves GET /api/v1/chat/models.
func (d Deps) listChatModelChoices(ctx context.Context, _ *struct{}) (*chatModelChoicesOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	list, err := p.Tenant.ChatModelChoices(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list chat model choices", err)
	}
	out := &chatModelChoicesOutput{}
	out.Body.Models = make([]chatModelChoice, 0, len(list))
	for _, m := range list {
		out.Body.Models = append(out.Body.Models, chatModelChoice{
			ID: strconv.FormatInt(m.ID, 10), Name: m.Name, Note: m.Note, Provider: m.Provider.Name,
			Local: ai.RunsLocally(m.Provider), Default: m.Default, Picked: m.Picked,
		})
	}
	return out, nil
}

// pickChatModel serves PUT /api/v1/chat/model.
func (d Deps) pickChatModel(ctx context.Context, in *pickChatModelInput) (*struct{}, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	id, err := chatModelID(in.Body.ID)
	if err != nil {
		return nil, err
	}
	switch err := p.Tenant.PickChatModel(ctx, id); {
	case errors.Is(err, store.ErrNotFound):
		return nil, errNoChatModel()
	case err != nil:
		return nil, internalError(ctx, d, "pick chat model", err)
	}
	return nil, nil
}
