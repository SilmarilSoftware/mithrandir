package store

import (
	"context"
	"errors"
	"testing"
)

func TestAIProvidersAndRoles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}

	p := AIProvider{ID: "prov-1", Type: "openai_compatible", Name: "Local", BaseURL: "http://llm:8080/v1", Tools: true, ContextTokens: 8192}
	got, err := a.CreateAIProvider(ctx, p)
	if err != nil || got.Name != "Local" || !got.Tools || got.JSONSchema || got.ContextTokens != 8192 || got.APIKeySealed != nil || !got.CreatedAt.Equal(t0) {
		t.Fatalf("CreateAIProvider = %+v, %v", got, err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov-x", Type: "bedrock", Name: "X"}); err == nil {
		t.Error("CreateAIProvider with an unknown type succeeded")
	}
	p.APIKeySealed, p.Name = []byte("sealed"), "Renamed"
	if got, err = a.UpdateAIProvider(ctx, p); err != nil || got.Name != "Renamed" || string(got.APIKeySealed) != "sealed" {
		t.Fatalf("UpdateAIProvider = %+v, %v", got, err)
	}
	if _, err := a.UpdateAIProvider(ctx, AIProvider{ID: "missing", Type: "ollama", Name: "M"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateAIProvider(missing) = %v, want ErrNotFound", err)
	}

	if err := a.SetAIRoleModel(ctx, AIRoleModel{Role: "chat", ProviderID: "prov-1", Model: "llama"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAIRoleModel(ctx, AIRoleModel{Role: "chat", ProviderID: "prov-1", Model: "qwen"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAIRoleModel(ctx, AIRoleModel{Role: "embed", ProviderID: "missing", Model: "e"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetAIRoleModel with an unknown provider = %v, want ErrNotFound", err)
	}
	roles, err := a.AIRoleModels(ctx)
	if err != nil || len(roles) != 1 || roles[0].Model != "qwen" || roles[0].ProviderID != "prov-1" {
		t.Fatalf("AIRoleModels = %+v, %v", roles, err)
	}

	if err := a.DeleteAIProvider(ctx, "prov-1"); !errors.Is(err, ErrAIProviderInUse) {
		t.Errorf("DeleteAIProvider in use = %v, want ErrAIProviderInUse", err)
	}
	if err := a.DeleteAIProvider(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteAIProvider(missing) = %v, want ErrNotFound", err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM ai_role_models"); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteAIProvider(ctx, "prov-1"); err != nil {
		t.Fatalf("DeleteAIProvider = %v", err)
	}
	if list, err := a.AIProviders(ctx); err != nil || len(list) != 0 {
		t.Errorf("AIProviders after delete = %+v, %v", list, err)
	}
}

func TestAIProvidersNeedAnActiveAdmin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleAdmin)
	_, member := mustUser(t, s, "plex-m", RoleMember)
	if _, err := member.Admin(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("member.Admin = %v, want ErrNotFound", err)
	}
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov-1", Type: "ollama", Name: "Ollama"}); err != nil {
		t.Fatal(err)
	}
	// Another admin sees the instance's providers; an Admin scope made
	// before its user was disabled sees and changes nothing.
	b, err := other.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if list, err := b.AIProviders(ctx); err != nil || len(list) != 1 {
		t.Fatalf("other admin AIProviders = %+v, %v", list, err)
	}
	if err := b.DisableUser(ctx, tn.UserID()); err != nil {
		t.Fatal(err)
	}
	if list, err := a.AIProviders(ctx); err != nil || len(list) != 0 {
		t.Errorf("disabled admin AIProviders = %+v, %v, want none", list, err)
	}
	if _, err := a.AIProvider(ctx, "prov-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin AIProvider = %v, want ErrNotFound", err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov-2", Type: "ollama", Name: "X"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin CreateAIProvider = %v, want ErrNotFound", err)
	}
	if err := a.SetAIRoleModel(ctx, AIRoleModel{Role: "chat", ProviderID: "prov-1", Model: "m"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin SetAIRoleModel = %v, want ErrNotFound", err)
	}
	if err := a.DeleteAIProvider(ctx, "prov-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin DeleteAIProvider = %v, want ErrNotFound", err)
	}
}

func TestBootstrapAIProviderOnlyOnAnEmptyInstance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	models := map[string]string{"chat": "demo-chat", "categorize": "demo-chat", "embed": "demo-embed"}
	added, err := s.BootstrapAIProvider(ctx, AIProvider{ID: "demo", Type: "openai_compatible", Name: "Demo", BaseURL: "http://x/v1"}, models)
	if err != nil || !added {
		t.Fatalf("BootstrapAIProvider = %v, %v", added, err)
	}
	added, err = s.BootstrapAIProvider(ctx, AIProvider{ID: "again", Type: "ollama", Name: "Again"}, models)
	if err != nil || added {
		t.Fatalf("second BootstrapAIProvider = %v, %v, want not added", added, err)
	}
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	roles, err := a.AIRoleModels(ctx)
	if err != nil || len(roles) != 3 {
		t.Fatalf("AIRoleModels = %+v, %v", roles, err)
	}
	for _, r := range roles {
		if r.ProviderID != "demo" || r.Model != models[r.Role] {
			t.Errorf("role %s = %+v", r.Role, r)
		}
	}
}

func TestBootstrapAIRoleOnlyWhileTheRoleIsUnpicked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "ollama", Type: "ollama", Name: "Ollama", BaseURL: "http://ollama:11434"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAIRoleModel(ctx, AIRoleModel{Role: "chat", ProviderID: "ollama", Model: "qwen3"}); err != nil {
		t.Fatal(err)
	}
	builtin := AIProvider{ID: "builtin", Type: "builtin", Name: "Built-in"}

	added, err := s.BootstrapAIRole(ctx, builtin, "embed", "granite-embedding-small-english-r2")
	if err != nil || !added {
		t.Fatalf("BootstrapAIRole = %v, %v; want added", added, err)
	}
	// A second run finds the role picked and adds nothing.
	added, err = s.BootstrapAIRole(ctx, AIProvider{ID: "builtin-2", Type: "builtin", Name: "Built-in"}, "embed", "granite-embedding-small-english-r2")
	if err != nil || added {
		t.Fatalf("second BootstrapAIRole = %v, %v; want not added", added, err)
	}
	// A picked role is never changed.
	added, err = s.BootstrapAIRole(ctx, builtin, "chat", "granite-embedding-small-english-r2")
	if err != nil || added {
		t.Fatalf("BootstrapAIRole(chat) = %v, %v; want not added", added, err)
	}
	providers, err := a.AIProviders(ctx)
	if err != nil || len(providers) != 2 {
		t.Fatalf("AIProviders = %+v, %v; want Ollama and one builtin", providers, err)
	}
	roles, err := a.AIRoleModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]AIRoleModel{
		"chat":  {Role: "chat", ProviderID: "ollama", Model: "qwen3"},
		"embed": {Role: "embed", ProviderID: "builtin", Model: "granite-embedding-small-english-r2"},
	}
	if len(roles) != len(want) {
		t.Fatalf("AIRoleModels = %+v", roles)
	}
	for _, r := range roles {
		if w := want[r.Role]; r.ProviderID != w.ProviderID || r.Model != w.Model {
			t.Errorf("role %s = %+v, want %+v", r.Role, r, w)
		}
	}
}

func TestBootstrapAIRoleReusesAProviderOfTheSameType(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "mine", Type: "builtin", Name: "My builtin"}); err != nil {
		t.Fatal(err)
	}
	added, err := s.BootstrapAIRole(ctx, AIProvider{ID: "new", Type: "builtin", Name: "Built-in"}, "embed", "granite-embedding-small-english-r2")
	if err != nil || !added {
		t.Fatalf("BootstrapAIRole = %v, %v; want added", added, err)
	}
	providers, err := a.AIProviders(ctx)
	if err != nil || len(providers) != 1 {
		t.Fatalf("AIProviders = %+v, %v; want only the existing builtin", providers, err)
	}
	roles, err := a.AIRoleModels(ctx)
	if err != nil || len(roles) != 1 || roles[0].ProviderID != "mine" {
		t.Fatalf("AIRoleModels = %+v, %v; want embed on the existing builtin", roles, err)
	}
}

func TestBuiltinProviderMigrationKeepsProvidersRolesAndUsage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 18); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO ai_providers (id, type, name, base_url, created_at, updated_at, monthly_token_cap)
		 VALUES ('prov-1', 'ollama', 'Ollama', 'http://ollama:11434', 1, 2, 500)`,
		`INSERT INTO ai_role_models (role, provider_id, model, updated_at) VALUES ('embed', 'prov-1', 'embeddinggemma', 3)`,
		`INSERT INTO ai_usage (provider_id, role, model, input_tokens, output_tokens, latency_ms, ok, created_at)
		 VALUES ('prov-1', 'embed', 'embeddinggemma', 10, 0, 5, 1, 4)`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := s.db.QueryRowContext(ctx, `SELECT p.name || '/' || p.monthly_token_cap || '/' || r.model || '/' || u.input_tokens
		FROM ai_providers p JOIN ai_role_models r ON r.provider_id = p.id JOIN ai_usage u ON u.provider_id = p.id`).Scan(&got); err != nil || got != "Ollama/500/embeddinggemma/10" {
		t.Errorf("after migrating = %q, %v, want the provider, its role and its usage kept", got, err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO ai_providers (id, type, name, created_at, updated_at) VALUES ('prov-2', 'builtin', 'Built in', 5, 5)`); err != nil {
		t.Errorf("insert a builtin provider: %v", err)
	}
	// The foreign keys still hold: a provider in use cannot go, and its
	// usage goes with it once its role moves.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM ai_providers WHERE id = 'prov-1'`); err == nil {
		t.Error("deleted a provider a role uses")
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE ai_role_models SET provider_id = 'prov-2' WHERE role = 'embed'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM ai_providers WHERE id = 'prov-1'`); err != nil {
		t.Fatal(err)
	}
	var usage int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM ai_usage`).Scan(&usage); err != nil || usage != 0 {
		t.Errorf("usage rows after deleting the provider = %d, %v, want 0", usage, err)
	}
}

func TestBuiltinGraniteMigrationRenamesTheBuiltinModel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 22); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO ai_providers (id, type, name, created_at, updated_at) VALUES ('builtin', 'builtin', 'Built in', 1, 1)`,
		`INSERT INTO ai_providers (id, type, name, base_url, created_at, updated_at) VALUES ('ollama', 'ollama', 'Ollama', 'http://ollama:11434', 1, 1)`,
		`INSERT INTO ai_role_models (role, provider_id, model, updated_at) VALUES ('embed', 'builtin', 'all-minilm-l6-v2', 2)`,
		// An Ollama model of the same name is another model and stays.
		`INSERT INTO ai_role_models (role, provider_id, model, updated_at) VALUES ('chat', 'ollama', 'all-minilm-l6-v2', 2)`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	models := map[string]string{}
	rows, err := s.db.QueryContext(ctx, `SELECT role, model FROM ai_role_models`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var role, model string
		if err := rows.Scan(&role, &model); err != nil {
			t.Fatal(err)
		}
		models[role] = model
	}
	if models["embed"] != "granite-embedding-small-english-r2" || models["chat"] != "all-minilm-l6-v2" {
		t.Errorf("roles after migrating = %v, want only the builtin role renamed", models)
	}
}
