package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type modelCapabilities struct {
	Tools         bool `json:"tools" doc:"Native tool calling"`
	JSONSchema    bool `json:"jsonSchema" doc:"The host enforces a JSON schema on replies"`
	Streaming     bool `json:"streaming"`
	ContextTokens int  `json:"contextTokens" minimum:"0" doc:"Context window in tokens, or 0 if unknown"`
}

type modelProvider struct {
	ID           string            `json:"id"`
	Type         string            `json:"type" enum:"openai_compatible,ollama,anthropic,google"`
	Name         string            `json:"name"`
	BaseURL      string            `json:"baseUrl" doc:"Empty for a cloud provider's default endpoint"`
	APIKeySet    bool              `json:"apiKeySet" doc:"Whether a key is stored. The key itself is never returned."`
	Capabilities modelCapabilities `json:"capabilities"`
	CreatedAt    time.Time         `json:"createdAt"`
	UpdatedAt    time.Time         `json:"updatedAt"`
}

type modelProviderBody struct {
	Type         string            `json:"type" enum:"openai_compatible,ollama,anthropic,google"`
	Name         string            `json:"name" minLength:"1" maxLength:"100"`
	BaseURL      string            `json:"baseUrl,omitempty" maxLength:"2048" doc:"Required for openai_compatible and ollama"`
	APIKey       *string           `json:"apiKey,omitempty" maxLength:"4096" doc:"Write-only. Omit to keep the stored key; an empty string removes it."`
	Capabilities modelCapabilities `json:"capabilities,omitempty"`
}

type modelProviderOutput struct{ Body modelProvider }

type modelProvidersOutput struct {
	Body struct {
		Providers []modelProvider `json:"providers"`
	}
}

type modelRole struct {
	Role       string  `json:"role" enum:"chat,categorize,embed"`
	ProviderID *string `json:"providerId" doc:"Null when no model is picked for the role"`
	Model      *string `json:"model"`
}

type modelRolesOutput struct {
	Body struct {
		Roles []modelRole `json:"roles" doc:"Every role, in a fixed order"`
	}
}

type setModelRoleInput struct {
	Role string `path:"role" enum:"chat,categorize,embed"`
	Body struct {
		ProviderID string `json:"providerId" minLength:"1" maxLength:"64"`
		Model      string `json:"model" minLength:"1" maxLength:"200"`
	}
}

var modelRoles = []string{ai.ModelRoleChat, ai.ModelRoleCategorize, ai.ModelRoleEmbed}

// registerAdminAI adds the admin's model provider settings.
func registerAdminAI(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}

	huma.Register(api, huma.Operation{
		OperationID: "listModelProviders", Method: http.MethodGet, Path: "/api/v1/admin/model-providers",
		Summary: "Configured model providers", Tags: tags, Errors: errs,
	}, func(ctx context.Context, _ *struct{}) (*modelProvidersOutput, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		ps, err := a.AIProviders(ctx)
		if err != nil {
			return nil, internalError(ctx, d, "list model providers", err)
		}
		out := &modelProvidersOutput{}
		out.Body.Providers = make([]modelProvider, 0, len(ps))
		for _, p := range ps {
			out.Body.Providers = append(out.Body.Providers, toModelProvider(p))
		}
		return out, nil
	})

	saved := func(ctx context.Context, id string, p store.AIProvider, err error) (*modelProviderOutput, error) {
		switch {
		case errors.Is(err, ai.ErrInvalidSettings):
			return nil, huma.Error422UnprocessableEntity(err.Error())
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such model provider")
		case err != nil:
			return nil, internalError(ctx, d, id, err)
		}
		return &modelProviderOutput{Body: toModelProvider(p)}, nil
	}
	saveErrs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity}

	huma.Register(api, huma.Operation{
		OperationID: "createModelProvider", Method: http.MethodPost, Path: "/api/v1/admin/model-providers",
		Summary: "Add a model provider", Tags: tags, DefaultStatus: http.StatusCreated, Errors: saveErrs,
	}, func(ctx context.Context, in *struct{ Body modelProviderBody }) (*modelProviderOutput, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		p, err := d.AISettings.CreateProvider(ctx, a, in.Body.settings())
		return saved(ctx, "create model provider", p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateModelProvider", Method: http.MethodPut, Path: "/api/v1/admin/model-providers/{id}",
		Summary: "Replace a model provider's settings", Tags: tags, Errors: saveErrs,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id" maxLength:"64"`
		Body modelProviderBody
	}) (*modelProviderOutput, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		p, err := d.AISettings.UpdateProvider(ctx, a, in.ID, in.Body.settings())
		return saved(ctx, "update model provider", p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteModelProvider", Method: http.MethodDelete, Path: "/api/v1/admin/model-providers/{id}",
		Summary: "Remove a model provider no role uses", Tags: tags, DefaultStatus: http.StatusNoContent,
		Errors: append(errs, http.StatusConflict),
	}, func(ctx context.Context, in *struct {
		ID string `path:"id" maxLength:"64"`
	}) (*struct{}, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		switch err := a.DeleteAIProvider(ctx, in.ID); {
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such model provider")
		case errors.Is(err, store.ErrAIProviderInUse):
			return nil, huma.Error409Conflict("the provider is picked for a role; pick another first")
		case err != nil:
			return nil, internalError(ctx, d, "delete model provider", err)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listModelRoles", Method: http.MethodGet, Path: "/api/v1/admin/model-roles",
		Summary: "The provider and model picked for each role", Tags: tags, Errors: errs,
	}, func(ctx context.Context, _ *struct{}) (*modelRolesOutput, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		set, err := a.AIRoleModels(ctx)
		if err != nil {
			return nil, internalError(ctx, d, "list model roles", err)
		}
		out := &modelRolesOutput{}
		for _, role := range modelRoles {
			r := modelRole{Role: role}
			for _, m := range set {
				if m.Role == role {
					r.ProviderID, r.Model = &m.ProviderID, &m.Model
				}
			}
			out.Body.Roles = append(out.Body.Roles, r)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setModelRole", Method: http.MethodPut, Path: "/api/v1/admin/model-roles/{role}",
		Summary: "Pick the provider and model for a role", Tags: tags, DefaultStatus: http.StatusNoContent, Errors: errs,
	}, func(ctx context.Context, in *setModelRoleInput) (*struct{}, error) {
		a, err := adminScope(ctx)
		if err != nil {
			return nil, scopeError(ctx, d, err)
		}
		switch err := a.SetAIRoleModel(ctx, store.AIRoleModel{Role: in.Role, ProviderID: in.Body.ProviderID, Model: in.Body.Model}); {
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such model provider")
		case err != nil:
			return nil, internalError(ctx, d, "set model role", err)
		}
		return nil, nil
	})
}

func (b modelProviderBody) settings() ai.ProviderSettings {
	c := b.Capabilities
	return ai.ProviderSettings{
		Type: b.Type, Name: b.Name, BaseURL: b.BaseURL, APIKey: b.APIKey,
		Caps: ai.Capabilities{Tools: c.Tools, JSONSchema: c.JSONSchema, Streaming: c.Streaming, ContextTokens: c.ContextTokens},
	}
}

func toModelProvider(p store.AIProvider) modelProvider {
	return modelProvider{
		ID: p.ID, Type: p.Type, Name: p.Name, BaseURL: p.BaseURL, APIKeySet: len(p.APIKeySealed) > 0,
		Capabilities: modelCapabilities{Tools: p.Tools, JSONSchema: p.JSONSchema, Streaming: p.Streaming, ContextTokens: p.ContextTokens},
		CreatedAt:    p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}
