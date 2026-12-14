package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type chatModel struct {
	ID         string    `json:"id"`
	ProviderID string    `json:"providerId"`
	Model      string    `json:"model"`
	Name       string    `json:"name" doc:"The name people see when they pick it in chat"`
	Note       string    `json:"note" doc:"A short line people see under the name; empty for none"`
	Default    bool      `json:"default" doc:"New chats start on it. It is the chat role's model."`
	Local      bool      `json:"local" doc:"Its provider runs on the instance's own network (by its address), so chats with it stay there"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type chatModelOutput struct{ Body chatModel }

type chatModelsOutput struct {
	Body struct {
		Models []chatModel `json:"models" doc:"By name"`
	}
}

type chatModelText struct {
	Name string `json:"name" minLength:"1" maxLength:"60" doc:"The name people see"`
	Note string `json:"note,omitempty" maxLength:"120" doc:"A short line people see under the name"`
}

type addChatModelInput struct {
	Body struct {
		ProviderID string `json:"providerId" minLength:"1" maxLength:"64"`
		Model      string `json:"model" minLength:"1" maxLength:"200"`
		Name       string `json:"name" minLength:"1" maxLength:"60" doc:"The name people see"`
		Note       string `json:"note,omitempty" maxLength:"120" doc:"A short line people see under the name"`
	}
}

type updateChatModelInput struct {
	ID   string `path:"id" maxLength:"20"`
	Body chatModelText
}

type chatModelIDInput struct {
	ID string `path:"id" maxLength:"20"`
}

// chatModelID reads a chat model's ID from a path; one that is not a
// number names no chat model.
func chatModelID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, errNoChatModel()
	}
	return id, nil
}

// registerChatModels adds the chat models an admin offers people.
func registerChatModels(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	const base = "/api/v1/admin/chat-models"

	huma.Register(api, huma.Operation{
		OperationID: "listChatModels", Method: http.MethodGet, Path: base,
		Summary: "The chat models people can pick", Tags: tags, Errors: errs,
	}, d.listChatModels)

	huma.Register(api, huma.Operation{
		OperationID: "addChatModel", Method: http.MethodPost, Path: base,
		Summary: "Offer a provider's model for chat", Tags: tags, DefaultStatus: http.StatusCreated,
		Errors: append(errs, http.StatusConflict, http.StatusUnprocessableEntity),
	}, d.addChatModel)

	huma.Register(api, huma.Operation{
		OperationID: "updateChatModel", Method: http.MethodPut, Path: base + "/{id}",
		Summary: "Rename a chat model or change its note", Tags: tags,
		Errors: append(errs, http.StatusUnprocessableEntity),
	}, d.updateChatModel)

	huma.Register(api, huma.Operation{
		OperationID: "removeChatModel", Method: http.MethodDelete, Path: base + "/{id}",
		Summary: "Stop offering a chat model other than the default", Tags: tags, DefaultStatus: http.StatusNoContent,
		Errors: append(errs, http.StatusConflict),
	}, d.removeChatModel)

	huma.Register(api, huma.Operation{
		OperationID: "makeChatModelDefault", Method: http.MethodPut, Path: base + "/{id}/default",
		Summary: "Make a chat model the one new chats start on", Tags: tags, DefaultStatus: http.StatusNoContent, Errors: errs,
	}, d.makeChatModelDefault)
}

// listChatModels serves GET /api/v1/admin/chat-models.
func (d Deps) listChatModels(ctx context.Context, _ *struct{}) (*chatModelsOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	list, err := a.ChatModels(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list chat models", err)
	}
	providers, err := a.AIProviders(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list chat models", err)
	}
	local := map[string]bool{}
	for _, p := range providers {
		local[p.ID] = ai.RunsLocally(p)
	}
	out := &chatModelsOutput{}
	out.Body.Models = make([]chatModel, 0, len(list))
	for _, m := range list {
		out.Body.Models = append(out.Body.Models, toChatModel(m, local[m.ProviderID]))
	}
	return out, nil
}

// addChatModel serves POST /api/v1/admin/chat-models.
func (d Deps) addChatModel(ctx context.Context, in *addChatModelInput) (*chatModelOutput, error) {
	b := in.Body
	a, err := d.chatModelAdmin(ctx)
	if err != nil {
		return nil, err
	}
	p, err := d.adminProvider(ctx, b.ProviderID)
	if err != nil {
		return nil, err
	}
	if !ai.CanChat(p.Type) {
		return nil, huma.Error422UnprocessableEntity(p.Name + " only embeds; it has no chat models")
	}
	model := strings.TrimSpace(b.Model)
	if model == "" {
		return nil, huma.Error422UnprocessableEntity("pick one of " + p.Name + "'s models")
	}
	name, note, err := chatModelWords(chatModelText{Name: b.Name, Note: b.Note})
	if err != nil {
		return nil, err
	}
	m, err := a.AddChatModel(ctx, store.ChatModel{ProviderID: p.ID, Model: model, Name: name, Note: note})
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such model provider")
	case errors.Is(err, store.ErrChatModelOffered):
		return nil, huma.Error409Conflict(p.Name + " already offers " + model + " for chat")
	case err != nil:
		return nil, internalError(ctx, d, "add chat model", err)
	}
	return &chatModelOutput{Body: toChatModel(m, ai.RunsLocally(p))}, nil
}

// updateChatModel serves PUT /api/v1/admin/chat-models/{id}.
func (d Deps) updateChatModel(ctx context.Context, in *updateChatModelInput) (*chatModelOutput, error) {
	a, err := d.chatModelAdmin(ctx)
	if err != nil {
		return nil, err
	}
	id, err := chatModelID(in.ID)
	if err != nil {
		return nil, err
	}
	name, note, err := chatModelWords(in.Body)
	if err != nil {
		return nil, err
	}
	m, err := a.UpdateChatModel(ctx, store.ChatModel{ID: id, Name: name, Note: note})
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, errNoChatModel()
	case err != nil:
		return nil, internalError(ctx, d, "update chat model", err)
	}
	p, err := a.AIProvider(ctx, m.ProviderID)
	if err != nil {
		return nil, internalError(ctx, d, "load chat model provider", err)
	}
	return &chatModelOutput{Body: toChatModel(m, ai.RunsLocally(p))}, nil
}

// removeChatModel serves DELETE /api/v1/admin/chat-models/{id}.
func (d Deps) removeChatModel(ctx context.Context, in *chatModelIDInput) (*struct{}, error) {
	a, err := d.chatModelAdmin(ctx)
	if err != nil {
		return nil, err
	}
	id, err := chatModelID(in.ID)
	if err != nil {
		return nil, err
	}
	switch err := a.RemoveChatModel(ctx, id); {
	case errors.Is(err, store.ErrNotFound):
		return nil, errNoChatModel()
	case errors.Is(err, store.ErrChatModelDefault):
		return nil, huma.Error409Conflict("new chats start on this model; make another the default first")
	case err != nil:
		return nil, internalError(ctx, d, "remove chat model", err)
	}
	return nil, nil
}

// makeChatModelDefault serves PUT /api/v1/admin/chat-models/{id}/default.
func (d Deps) makeChatModelDefault(ctx context.Context, in *chatModelIDInput) (*struct{}, error) {
	a, err := d.chatModelAdmin(ctx)
	if err != nil {
		return nil, err
	}
	id, err := chatModelID(in.ID)
	if err != nil {
		return nil, err
	}
	switch err := a.MakeChatModelDefault(ctx, id); {
	case errors.Is(err, store.ErrNotFound):
		return nil, errNoChatModel()
	case err != nil:
		return nil, internalError(ctx, d, "make chat model default", err)
	}
	return nil, nil
}

// chatModelAdmin is the admin scope for a change to the chat models, which
// a demo's fixed model settings refuse.
func (d Deps) chatModelAdmin(ctx context.Context) (*store.Admin, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	if d.AISettings.Fixed() {
		return nil, errSettingsFixed()
	}
	return a, nil
}

// chatModelWords trims the name and note people see; a blank name is refused.
func chatModelWords(t chatModelText) (name, note string, err error) {
	name, note = strings.TrimSpace(t.Name), strings.TrimSpace(t.Note)
	if name == "" {
		return "", "", huma.Error422UnprocessableEntity("give the model a name people will see")
	}
	return name, note, nil
}

func errNoChatModel() error { return huma.Error404NotFound("no such chat model") }

func toChatModel(m store.ChatModel, local bool) chatModel {
	return chatModel{
		ID: strconv.FormatInt(m.ID, 10), ProviderID: m.ProviderID, Model: m.Model, Name: m.Name, Note: m.Note, Default: m.Default, Local: local,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
