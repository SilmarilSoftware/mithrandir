package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// ErrAIProviderInUse means the provider is still picked for a role.
var ErrAIProviderInUse = errors.New("store: the provider is picked for a role")

// AIProvider is a configured model host. APIKeySealed is nil when the
// provider has no key, else sealed with associated data bound to ID.
type AIProvider struct {
	ID            string
	Type          string
	Name          string
	BaseURL       string
	APIKeySealed  []byte
	Tools         bool
	JSONSchema    bool
	Streaming     bool
	ContextTokens int
	// MonthlyTokenCap refuses calls once the provider has used this many
	// tokens in the calendar month (UTC). Zero means no cap.
	MonthlyTokenCap int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// AIRoleModel is the provider and model picked for one role.
type AIRoleModel struct {
	Role       string
	ProviderID string
	Model      string
	UpdatedAt  time.Time
}

// AIProviders lists the providers by name.
func (a *Admin) AIProviders(ctx context.Context) ([]AIProvider, error) {
	rows, err := a.t.s.q.AdminListAIProviders(ctx, a.t.userID)
	if err != nil {
		return nil, fmt.Errorf("list ai providers: %w", err)
	}
	out := make([]AIProvider, 0, len(rows))
	for _, r := range rows {
		out = append(out, aiProviderFromRow(r))
	}
	return out, nil
}

// AIProvider returns one provider.
func (a *Admin) AIProvider(ctx context.Context, id string) (AIProvider, error) {
	row, err := a.t.s.q.AdminGetAIProvider(ctx, db.AdminGetAIProviderParams{ID: id, AdminID: a.t.userID})
	if err != nil {
		return AIProvider{}, notFound("ai provider", err)
	}
	return aiProviderFromRow(row), nil
}

// CreateAIProvider adds a provider. p.ID is required: the caller seals the
// API key against it.
func (a *Admin) CreateAIProvider(ctx context.Context, p AIProvider) (AIProvider, error) {
	if p.ID == "" {
		return AIProvider{}, errors.New("create ai provider: ID is required")
	}
	r := aiProviderParams(p, a.t.s.nowMillis())
	n, err := a.t.s.q.AdminCreateAIProvider(ctx, db.AdminCreateAIProviderParams{
		ID: r.ID, Type: r.Type, Name: r.Name, BaseUrl: r.BaseUrl, ApiKeySealed: r.ApiKeySealed,
		SupportsTools: r.SupportsTools, SupportsJsonSchema: r.SupportsJsonSchema, SupportsStreaming: r.SupportsStreaming,
		ContextTokens: r.ContextTokens, MonthlyTokenCap: r.MonthlyTokenCap, Now: r.Now, AdminID: a.t.userID,
	})
	if err := rowsOrNotFound("create ai provider", n, err); err != nil {
		return AIProvider{}, err
	}
	return a.AIProvider(ctx, p.ID)
}

// UpdateAIProvider replaces every field of the provider p.ID.
func (a *Admin) UpdateAIProvider(ctx context.Context, p AIProvider) (AIProvider, error) {
	r := aiProviderParams(p, a.t.s.nowMillis())
	n, err := a.t.s.q.AdminUpdateAIProvider(ctx, db.AdminUpdateAIProviderParams{
		Type: r.Type, Name: r.Name, BaseUrl: r.BaseUrl, ApiKeySealed: r.ApiKeySealed,
		SupportsTools: r.SupportsTools, SupportsJsonSchema: r.SupportsJsonSchema, SupportsStreaming: r.SupportsStreaming,
		ContextTokens: r.ContextTokens, MonthlyTokenCap: r.MonthlyTokenCap, Now: r.Now, ID: r.ID, AdminID: a.t.userID,
	})
	if err := rowsOrNotFound("update ai provider", n, err); err != nil {
		return AIProvider{}, err
	}
	return a.AIProvider(ctx, p.ID)
}

// DeleteAIProvider removes a provider. It returns ErrNotFound for an unknown
// one and ErrAIProviderInUse while a role still uses it.
func (a *Admin) DeleteAIProvider(ctx context.Context, id string) error {
	n, err := a.t.s.q.AdminDeleteAIProvider(ctx, db.AdminDeleteAIProviderParams{ID: id, AdminID: a.t.userID})
	if err != nil {
		return fmt.Errorf("delete ai provider: %w", err)
	}
	if n > 0 {
		return nil
	}
	if _, err := a.AIProvider(ctx, id); err != nil {
		return err
	}
	return ErrAIProviderInUse
}

// AIRoleModels lists the roles that have a model picked, by role.
func (a *Admin) AIRoleModels(ctx context.Context) ([]AIRoleModel, error) {
	rows, err := a.t.s.q.AdminListAIRoleModels(ctx, a.t.userID)
	if err != nil {
		return nil, fmt.Errorf("list ai role models: %w", err)
	}
	out := make([]AIRoleModel, 0, len(rows))
	for _, r := range rows {
		out = append(out, AIRoleModel{Role: r.Role, ProviderID: r.ProviderID, Model: r.Model, UpdatedAt: fromMillis(r.UpdatedAt)})
	}
	return out, nil
}

// SetAIRoleModel picks the provider and model for a role. An unknown
// provider is ErrNotFound.
func (a *Admin) SetAIRoleModel(ctx context.Context, m AIRoleModel) error {
	n, err := a.t.s.q.AdminSetAIRoleModel(ctx, db.AdminSetAIRoleModelParams{
		Role: m.Role, Model: m.Model, Now: a.t.s.nowMillis(), ProviderID: m.ProviderID, AdminID: a.t.userID,
	})
	return rowsOrNotFound("set ai role model", n, err)
}

// BootstrapAIProvider adds p and picks it for the given roles (role to
// model), but only on an instance with no provider yet. It reports whether
// it added p. Demo mode and the config's bootstrap provider use it at
// startup, before anyone signs in.
func (s *Store) BootstrapAIProvider(ctx context.Context, p AIProvider, models map[string]string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("bootstrap ai provider: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q, now := s.q.WithTx(tx), s.nowMillis()
	n, err := q.BootstrapAIProvider(ctx, aiProviderParams(p, now))
	if err != nil || n == 0 {
		return false, err
	}
	for role, model := range models {
		if err := q.BootstrapAIRoleModel(ctx, db.BootstrapAIRoleModelParams{Role: role, ProviderID: p.ID, Model: model, Now: now}); err != nil {
			return false, fmt.Errorf("bootstrap ai role %s: %w", role, err)
		}
	}
	return true, tx.Commit()
}

// RepointDemoModel moves the provider demo mode seeded to baseURL, the fake
// model's address at this start, since the fake gets a new loopback port each
// time. Demo mode calls it at startup so a demo on a kept database still
// reaches its fake model.
func (s *Store) RepointDemoModel(ctx context.Context, baseURL string) error {
	_, err := s.q.BootstrapRepointDemoModel(ctx, db.BootstrapRepointDemoModelParams{BaseUrl: baseURL, Now: s.nowMillis()})
	if err != nil {
		return fmt.Errorf("repoint demo model: %w", err)
	}
	return nil
}

// BootstrapAIRole picks model for role while no model is picked for it,
// on the first provider of p's type, adding p when there is none. A picked
// role is never changed. It reports whether it picked the role. Startup
// uses it to make the builtin embedder the default Embed model.
func (s *Store) BootstrapAIRole(ctx context.Context, p AIProvider, role, model string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("bootstrap ai role %s: %w", role, err)
	}
	defer func() { _ = tx.Rollback() }()
	q, now := s.q.WithTx(tx), s.nowMillis()
	picked, err := q.BootstrapAIRolePicked(ctx, role)
	if err != nil || picked {
		return false, err
	}
	ids, err := q.BootstrapAIProviderOfType(ctx, p.Type)
	if err != nil {
		return false, err
	}
	providerID := p.ID
	if len(ids) > 0 {
		providerID = ids[0]
	} else if err := q.BootstrapAddAIProvider(ctx, db.BootstrapAddAIProviderParams(aiProviderParams(p, now))); err != nil {
		return false, fmt.Errorf("bootstrap ai provider: %w", err)
	}
	if err := q.BootstrapAIRoleModel(ctx, db.BootstrapAIRoleModelParams{Role: role, ProviderID: providerID, Model: model, Now: now}); err != nil {
		return false, fmt.Errorf("bootstrap ai role %s: %w", role, err)
	}
	return true, tx.Commit()
}

func aiProviderParams(p AIProvider, now int64) db.BootstrapAIProviderParams {
	return db.BootstrapAIProviderParams{
		ID: p.ID, Type: p.Type, Name: p.Name, BaseUrl: p.BaseURL, ApiKeySealed: p.APIKeySealed,
		SupportsTools: boolInt(p.Tools), SupportsJsonSchema: boolInt(p.JSONSchema), SupportsStreaming: boolInt(p.Streaming),
		ContextTokens: int64(p.ContextTokens), MonthlyTokenCap: p.MonthlyTokenCap, Now: now,
	}
}

func aiProviderFromRow(r db.AiProvider) AIProvider {
	return AIProvider{
		ID: r.ID, Type: r.Type, Name: r.Name, BaseURL: r.BaseUrl, APIKeySealed: r.ApiKeySealed,
		Tools: r.SupportsTools == 1, JSONSchema: r.SupportsJsonSchema == 1, Streaming: r.SupportsStreaming == 1,
		ContextTokens: int(r.ContextTokens), MonthlyTokenCap: r.MonthlyTokenCap, CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
