package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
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
	ID              string            `json:"id"`
	Type            string            `json:"type" enum:"openai_compatible,ollama,anthropic,google,builtin"`
	Name            string            `json:"name"`
	BaseURL         string            `json:"baseUrl" doc:"Empty for a cloud provider's default endpoint"`
	APIKeySet       bool              `json:"apiKeySet" doc:"Whether a key is stored. The key itself is never returned."`
	Capabilities    modelCapabilities `json:"capabilities"`
	MonthlyTokenCap int64             `json:"monthlyTokenCap" doc:"Calls are refused once the provider uses this many tokens in a calendar month (UTC); 0 means no cap"`
	Roles           []string          `json:"roles,omitempty" enum:"chat,categorize,embed" doc:"The roles the provider can be picked for: Anthropic has no embedding models, and the built-in provider serves only embeddings"`
	CreatedAt       time.Time         `json:"createdAt"`
	UpdatedAt       time.Time         `json:"updatedAt"`
}

type modelProviderBody struct {
	Type            string            `json:"type" enum:"openai_compatible,ollama,anthropic,google,builtin"`
	Name            string            `json:"name" minLength:"1" maxLength:"100"`
	BaseURL         string            `json:"baseUrl,omitempty" maxLength:"2048" doc:"Required for openai_compatible and ollama; empty for builtin"`
	APIKey          *string           `json:"apiKey,omitempty" maxLength:"4096" doc:"Write-only. Omit to keep the stored key; an empty string removes it."`
	Capabilities    modelCapabilities `json:"capabilities,omitempty"`
	MonthlyTokenCap *int64            `json:"monthlyTokenCap,omitempty" minimum:"0" doc:"Tokens per calendar month (UTC) before calls are refused; 0 means no cap. Omit to keep the stored cap (none on create)."`
}

type modelProviderOutput struct{ Body modelProvider }

type modelProvidersOutput struct {
	Body struct {
		Providers []modelProvider `json:"providers"`
		Fixed     bool            `json:"fixed" doc:"True on a demo instance, whose model settings cannot be changed and only call the bundled fake model"`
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
	registerProviderChecks(api, d)
	registerModelUsage(api, d)
	registerChatModels(api, d)
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}

	huma.Register(api, huma.Operation{
		OperationID: "listModelProviders", Method: http.MethodGet, Path: "/api/v1/admin/model-providers",
		Summary: "Configured model providers", Tags: tags, Errors: errs,
	}, d.listModelProviders)

	saveErrs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity}

	huma.Register(api, huma.Operation{
		OperationID: "createModelProvider", Method: http.MethodPost, Path: "/api/v1/admin/model-providers",
		Summary: "Add a model provider", Tags: tags, DefaultStatus: http.StatusCreated, Errors: saveErrs,
	}, d.createModelProvider)

	huma.Register(api, huma.Operation{
		OperationID: "updateModelProvider", Method: http.MethodPut, Path: "/api/v1/admin/model-providers/{id}",
		Summary: "Replace a model provider's settings", Tags: tags, Errors: saveErrs,
	}, d.updateModelProvider)

	huma.Register(api, huma.Operation{
		OperationID: "deleteModelProvider", Method: http.MethodDelete, Path: "/api/v1/admin/model-providers/{id}",
		Summary: "Remove a model provider no role uses", Tags: tags, DefaultStatus: http.StatusNoContent,
		Description: "The chat models it offered go with it.",
		Errors:      append(errs, http.StatusConflict),
	}, d.deleteModelProvider)

	huma.Register(api, huma.Operation{
		OperationID: "listModelRoles", Method: http.MethodGet, Path: "/api/v1/admin/model-roles",
		Summary: "The provider and model picked for each role", Tags: tags, Errors: errs,
	}, d.listModelRoles)

	huma.Register(api, huma.Operation{
		OperationID: "setModelRole", Method: http.MethodPut, Path: "/api/v1/admin/model-roles/{role}",
		Summary: "Pick the provider and model for a role", Tags: tags, DefaultStatus: http.StatusNoContent,
		Errors: append(errs, http.StatusUnprocessableEntity),
	}, d.setModelRole)
}

// createModelProvider serves POST /api/v1/admin/model-providers.
func (d Deps) createModelProvider(ctx context.Context, in *struct{ Body modelProviderBody }) (*modelProviderOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	p, err := d.AISettings.CreateProvider(ctx, a, in.Body.settings())
	return d.savedProvider(ctx, "create model provider", p, err)
}

// updateModelProvider serves PUT /api/v1/admin/model-providers/{id}.
func (d Deps) updateModelProvider(ctx context.Context, in *struct {
	ID   string `path:"id" maxLength:"64"`
	Body modelProviderBody
}) (*modelProviderOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	p, err := d.AISettings.UpdateProvider(ctx, a, in.ID, in.Body.settings())
	return d.savedProvider(ctx, "update model provider", p, err)
}

// listModelProviders serves GET /api/v1/admin/model-providers.
func (d Deps) listModelProviders(ctx context.Context, _ *struct{}) (*modelProvidersOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	ps, err := a.AIProviders(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list model providers", err)
	}
	out := &modelProvidersOutput{}
	out.Body.Fixed = d.AISettings.Fixed()
	out.Body.Providers = make([]modelProvider, 0, len(ps))
	for _, p := range ps {
		out.Body.Providers = append(out.Body.Providers, toModelProvider(p))
	}
	return out, nil
}

// deleteModelProvider serves DELETE /api/v1/admin/model-providers/{id}.
func (d Deps) deleteModelProvider(ctx context.Context, in *struct {
	ID string `path:"id" maxLength:"64"`
}) (*struct{}, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	if d.AISettings.Fixed() {
		return nil, errSettingsFixed()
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
}

// listModelRoles serves GET /api/v1/admin/model-roles.
func (d Deps) listModelRoles(ctx context.Context, _ *struct{}) (*modelRolesOutput, error) {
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
}

// setModelRole serves PUT /api/v1/admin/model-roles/{role}.
func (d Deps) setModelRole(ctx context.Context, in *setModelRoleInput) (*struct{}, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	if d.AISettings.Fixed() {
		return nil, errSettingsFixed()
	}
	switch p, err := a.AIProvider(ctx, in.Body.ProviderID); {
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such model provider")
	case err != nil:
		return nil, internalError(ctx, d, "load model provider", err)
	case in.Role == ai.ModelRoleEmbed && !ai.CanEmbed(p.Type):
		return nil, huma.Error422UnprocessableEntity(p.Name + " has no embedding models; pick another provider for Embed")
	case !ai.ServesRole(p, in.Role):
		return nil, huma.Error422UnprocessableEntity(p.Name + " serves only " + strings.Join(servedRoles(p), " and ") + "; pick another provider for " + in.Role)
	}
	switch err := a.SetAIRoleModel(ctx, store.AIRoleModel{Role: in.Role, ProviderID: in.Body.ProviderID, Model: in.Body.Model}); {
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such model provider")
	case err != nil:
		return nil, internalError(ctx, d, "set model role", err)
	}
	return nil, nil
}

type capabilityCheck struct {
	OK    bool   `json:"ok"`
	Kind  string `json:"kind,omitempty" enum:"auth,unreachable,model,cap,unsupported,other" doc:"What kind of failure it was, when the check failed: auth (the key was rejected), unreachable, model (no such model), cap (the monthly token cap is reached), unsupported (the model answered but could not do it) or other"`
	Error string `json:"error,omitempty" doc:"Why the check failed, in one short sentence. The host's own error stays in the server log."`
}

type testModelProviderInput struct {
	ID   string `path:"id" maxLength:"64"`
	Body struct {
		Model string `json:"model" minLength:"1" maxLength:"200" doc:"The model to test"`
	}
}

type testModelProviderOutput struct {
	Body struct {
		Model            string          `json:"model"`
		Tools            capabilityCheck `json:"tools" doc:"A tiny tool call"`
		StructuredOutput capabilityCheck `json:"structuredOutput" doc:"A tiny JSON schema call"`
	}
}

type providerModelsOutput struct {
	Body struct {
		Listable     bool                         `json:"listable" doc:"False when the host cannot list its models; type a model name instead"`
		Models       []string                     `json:"models"`
		Capabilities map[string]modelCapabilities `json:"capabilities,omitempty" doc:"What each model supports, by model name, for hosts that report it (such as OpenRouter). Use it to fill the provider's capability flags."`
	}
}

type modelProviderPreset struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Type         string            `json:"type" enum:"openai_compatible,ollama,anthropic,google,builtin"`
	BaseURL      string            `json:"baseUrl" doc:"Empty for a cloud provider's default endpoint"`
	AuthHeader   string            `json:"authHeader" doc:"How the host takes the API key, such as 'Authorization: Bearer'; empty when it takes none"`
	ModelList    string            `json:"modelList" enum:"openai,ollama,anthropic,google" doc:"How the host lists its models"`
	KeyRequired  bool              `json:"keyRequired"`
	Supported    bool              `json:"supported" doc:"False for a host Mithrandir cannot call yet"`
	Capabilities modelCapabilities `json:"capabilities" doc:"What the host's models typically support, to fill a new provider's flags; a context of 0 means it varies by model"`
	Note         string            `json:"note,omitempty"`
	Suggested    modelSuggestions  `json:"suggested" doc:"The model to suggest for each job; on a host with tiers, only the ones every tier shares"`
	Tiers        []hardwareTier    `json:"tiers,omitempty" doc:"Hardware tiers for a local host, smallest first; a provider's tier is the largest whose context window fits its own"`
}

type modelSuggestions struct {
	Chat       string `json:"chat,omitempty"`
	Categorize string `json:"categorize,omitempty"`
	Embed      string `json:"embed,omitempty"`
}

type hardwareTier struct {
	ID            string           `json:"id" enum:"basic,standard,large"`
	Label         string           `json:"label"`
	ContextTokens int              `json:"contextTokens" doc:"The context window a new provider on this tier is set to"`
	Suggested     modelSuggestions `json:"suggested" doc:"The model to suggest for each job on this tier"`
}

func toModelSuggestions(s ai.Suggested) modelSuggestions {
	return modelSuggestions{Chat: s.Chat, Categorize: s.Categorize, Embed: s.Embed}
}

// presetTiers lists a preset's hardware tiers with what each suggests, or
// none for a host whose suggestions do not depend on the hardware.
func presetTiers(preset string) []hardwareTier {
	if !ai.HasTiers(preset) {
		return nil
	}
	var out []hardwareTier
	for _, t := range ai.Tiers() {
		out = append(out, hardwareTier{ID: t.ID, Label: t.Label, ContextTokens: t.ContextTokens, Suggested: toModelSuggestions(ai.SuggestedModels(preset, t.ID))})
	}
	return out
}

type modelProviderPresetsOutput struct {
	Body struct {
		Presets []modelProviderPreset `json:"presets" doc:"In display order"`
	}
}

// registerProviderChecks adds the presets, the Test button and the model list.
func registerProviderChecks(api huma.API, d Deps) {
	tags := []string{"admin"}

	huma.Register(api, huma.Operation{
		OperationID: "listModelProviderPresets", Method: http.MethodGet, Path: "/api/v1/admin/model-provider-presets",
		Summary:     "Common hosts to fill in a new provider",
		Description: "Pick one, add an API key where it needs one, and save it as a provider.",
		Tags:        tags, Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, d.listModelProviderPresets)

	huma.Register(api, huma.Operation{
		OperationID: "testModelProvider", Method: http.MethodPost, Path: "/api/v1/admin/model-providers/{id}/test",
		Summary:     "Test a model's tool calling and structured output",
		Description: "Runs a tiny tool call and a tiny schema call against the model and reports which passed. A failed check is a result, not an error.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity},
	}, d.testModelProvider)

	huma.Register(api, huma.Operation{
		OperationID: "listProviderModels", Method: http.MethodGet, Path: "/api/v1/admin/model-providers/{id}/models",
		Summary: "Models the provider's host serves", Tags: tags,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusBadGateway},
	}, d.listProviderModels)
}

// testModelProvider serves POST /api/v1/admin/model-providers/{id}/test.
func (d Deps) testModelProvider(ctx context.Context, in *testModelProviderInput) (*testModelProviderOutput, error) {
	p, err := d.adminProvider(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	if !ai.CanChat(p.Type) {
		return nil, huma.Error422UnprocessableEntity(p.Name + " only embeds; it has no chat model to test")
	}
	host, err := d.AISettings.Connect(ctx, p)
	switch {
	case errors.Is(err, ai.ErrSettingsFixed):
		return nil, errSettingsFixed()
	case errors.Is(err, ai.ErrInvalidSettings), errors.Is(err, ai.ErrTypeUnsupported):
		return nil, huma.Error422UnprocessableEntity(err.Error())
	case err != nil:
		return nil, internalError(ctx, d, "connect model provider", err)
	}
	// Tools are always tried: the test is how an admin learns whether to
	// turn the flag on. The schema check follows the stored flag.
	caps := ai.Capabilities{Tools: true, JSONSchema: p.JSONSchema, ContextTokens: p.ContextTokens}
	res := ai.TestModel(ctx, d.AISettings.Metered(host.Model(in.Body.Model, caps), p, ai.ModelRoleTest, in.Body.Model))
	out := &testModelProviderOutput{}
	out.Body.Model = in.Body.Model
	explain := func(name string, r ai.CheckResult) capabilityCheck {
		switch {
		case r.OK:
			return capabilityCheck{OK: true}
		case r.Err == nil:
			return capabilityCheck{Kind: string(ai.FailureUnsupported), Error: r.Error}
		}
		f := ai.Explain(r.Err, p, in.Body.Model)
		d.Logger.WarnContext(ctx, "model check failed", "provider", p.ID, "model", in.Body.Model, "check", name, "kind", f.Kind, "err", r.Err)
		return capabilityCheck{Kind: string(f.Kind), Error: f.Message}
	}
	out.Body.Tools = explain("tools", res.Tools)
	out.Body.StructuredOutput = explain("structured", res.Structured)
	return out, nil
}

// listProviderModels serves GET /api/v1/admin/model-providers/{id}/models.
func (d Deps) listProviderModels(ctx context.Context, in *struct {
	ID string `path:"id" maxLength:"64"`
}) (*providerModelsOutput, error) {
	p, err := d.adminProvider(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	out := &providerModelsOutput{}
	out.Body.Models = []string{}
	models, err := d.AISettings.ListModels(ctx, p)
	switch {
	case errors.Is(err, ai.ErrListUnsupported):
		return out, nil
	case errors.Is(err, ai.ErrSettingsFixed):
		return nil, errSettingsFixed()
	case errors.Is(err, ai.ErrHost):
		f := ai.ExplainList(err, p)
		d.Logger.WarnContext(ctx, "list provider models", "provider", p.ID, "kind", f.Kind, "err", err)
		return nil, huma.Error502BadGateway(f.Message)
	case err != nil:
		return nil, internalError(ctx, d, "list provider models", err)
	}
	out.Body.Listable = true
	for _, m := range models {
		out.Body.Models = append(out.Body.Models, m.Name)
		if c := m.Caps; c != nil {
			if out.Body.Capabilities == nil {
				out.Body.Capabilities = map[string]modelCapabilities{}
			}
			out.Body.Capabilities[m.Name] = modelCapabilities{Tools: c.Tools, JSONSchema: c.JSONSchema, Streaming: c.Streaming, ContextTokens: c.ContextTokens}
		}
	}
	return out, nil
}

// listModelProviderPresets serves GET /api/v1/admin/model-provider-presets.
func (d Deps) listModelProviderPresets(ctx context.Context, _ *struct{}) (*modelProviderPresetsOutput, error) {
	if _, err := adminScope(ctx); err != nil {
		return nil, scopeError(ctx, d, err)
	}
	ps, err := ai.Presets()
	if err != nil {
		return nil, internalError(ctx, d, "list provider presets", err)
	}
	out := &modelProviderPresetsOutput{}
	out.Body.Presets = make([]modelProviderPreset, 0, len(ps))
	for _, p := range ps {
		c := p.Capabilities
		out.Body.Presets = append(out.Body.Presets, modelProviderPreset{
			ID: p.ID, Name: p.Name, Type: p.Type, BaseURL: p.BaseURL, AuthHeader: p.AuthHeader,
			ModelList: p.ModelList, KeyRequired: p.KeyRequired, Supported: p.Supported, Note: p.Note,
			Suggested: toModelSuggestions(ai.SuggestedModels(p.ID, "")), Tiers: presetTiers(p.ID),
			Capabilities: modelCapabilities{Tools: c.Tools, JSONSchema: c.JSONSchema, Streaming: c.Streaming, ContextTokens: c.ContextTokens},
		})
	}
	return out, nil
}

// errSettingsFixed refuses a change to a demo instance's model settings, or
// a call to a host other than its bundled fake model.
func errSettingsFixed() error { return huma.Error403Forbidden(ai.ErrSettingsFixed.Error()) }

func (b modelProviderBody) settings() ai.ProviderSettings {
	c := b.Capabilities
	return ai.ProviderSettings{
		Type: b.Type, Name: b.Name, BaseURL: b.BaseURL, APIKey: b.APIKey, MonthlyTokenCap: b.MonthlyTokenCap,
		Caps: ai.Capabilities{Tools: c.Tools, JSONSchema: c.JSONSchema, Streaming: c.Streaming, ContextTokens: c.ContextTokens},
	}
}

func toModelProvider(p store.AIProvider) modelProvider {
	return modelProvider{
		ID: p.ID, Type: p.Type, Name: p.Name, BaseURL: p.BaseURL, APIKeySet: len(p.APIKeySealed) > 0,
		Capabilities:    modelCapabilities{Tools: p.Tools, JSONSchema: p.JSONSchema, Streaming: p.Streaming, ContextTokens: p.ContextTokens},
		MonthlyTokenCap: p.MonthlyTokenCap, Roles: servedRoles(p), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func servedRoles(p store.AIProvider) []string {
	var out []string
	for _, r := range modelRoles {
		if ai.ServesRole(p, r) {
			out = append(out, r)
		}
	}
	return out
}

// savedProvider answers a create or update of a model provider.
func (d Deps) savedProvider(ctx context.Context, op string, p store.AIProvider, err error) (*modelProviderOutput, error) {
	switch {
	case errors.Is(err, ai.ErrSettingsFixed):
		return nil, errSettingsFixed()
	case errors.Is(err, ai.ErrInvalidSettings):
		return nil, huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such model provider")
	case err != nil:
		return nil, internalError(ctx, d, op, err)
	}
	return &modelProviderOutput{Body: toModelProvider(p)}, nil
}

// adminProvider loads model provider id for an admin, as an HTTP error when it cannot.
func (d Deps) adminProvider(ctx context.Context, id string) (store.AIProvider, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return store.AIProvider{}, scopeError(ctx, d, err)
	}
	p, err := a.AIProvider(ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return p, huma.Error404NotFound("no such model provider")
	case err != nil:
		return p, internalError(ctx, d, "load model provider", err)
	}
	return p, nil
}
