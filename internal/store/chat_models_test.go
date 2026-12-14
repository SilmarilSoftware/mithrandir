package store

import (
	"context"
	"errors"
	"testing"
)

// offered lists the admin's chat models as "name|note|default" by name.
func offered(t *testing.T, a *Admin) []string {
	t.Helper()
	list, err := a.ChatModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(list))
	for _, m := range list {
		s := m.Name + "|" + m.Note
		if m.Default {
			s += "|default"
		}
		out = append(out, s)
	}
	return out
}

func sameList(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestChatModelsOfferTheDefaultAndMore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"prov-1", "prov-2"} {
		if _, err := a.CreateAIProvider(ctx, AIProvider{ID: id, Type: "ollama", Name: id, BaseURL: "http://llm:11434"}); err != nil {
			t.Fatal(err)
		}
	}

	// Picking the chat role offers its model, named after it.
	if err := a.SetAIRoleModel(ctx, AIRoleModel{Role: "chat", ProviderID: "prov-1", Model: "llama"}); err != nil {
		t.Fatal(err)
	}
	if got := offered(t, a); !sameList(got, []string{"llama||default"}) {
		t.Fatalf("after picking chat, offered = %q", got)
	}

	qwen, err := a.AddChatModel(ctx, ChatModel{ProviderID: "prov-1", Model: "qwen", Name: "Qwen", Note: "Quick answers"})
	if err != nil || qwen.ID == 0 || qwen.Model != "qwen" || qwen.ProviderID != "prov-1" || qwen.Default || !qwen.CreatedAt.Equal(t0) {
		t.Fatalf("AddChatModel = %+v, %v", qwen, err)
	}
	if _, err := a.AddChatModel(ctx, ChatModel{ProviderID: "prov-1", Model: "qwen", Name: "Again"}); !errors.Is(err, ErrChatModelOffered) {
		t.Errorf("AddChatModel of an offered model = %v, want ErrChatModelOffered", err)
	}
	if _, err := a.AddChatModel(ctx, ChatModel{ProviderID: "missing", Model: "x", Name: "X"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("AddChatModel on an unknown provider = %v, want ErrNotFound", err)
	}
	// The same model on another provider is another offer.
	other, err := a.AddChatModel(ctx, ChatModel{ProviderID: "prov-2", Model: "qwen", Name: "Big Qwen"})
	if err != nil {
		t.Fatal(err)
	}
	if got := offered(t, a); !sameList(got, []string{"Big Qwen|", "llama||default", "Qwen|Quick answers"}) {
		t.Fatalf("offered = %q", got)
	}

	if got, err := a.UpdateChatModel(ctx, ChatModel{ID: qwen.ID, Name: "Qwen 3", Note: "Fast"}); err != nil || got.Name != "Qwen 3" || got.Note != "Fast" || got.Model != "qwen" {
		t.Errorf("UpdateChatModel = %+v, %v", got, err)
	}
	if _, err := a.UpdateChatModel(ctx, ChatModel{ID: 999, Name: "X"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateChatModel(missing) = %v, want ErrNotFound", err)
	}

	// The default stays offered until another model is the default.
	llama := firstNamed(t, a, "llama")
	if err := a.RemoveChatModel(ctx, llama.ID); !errors.Is(err, ErrChatModelDefault) {
		t.Errorf("RemoveChatModel of the default = %v, want ErrChatModelDefault", err)
	}
	if err := a.MakeChatModelDefault(ctx, qwen.ID); err != nil {
		t.Fatal(err)
	}
	if roles, err := a.AIRoleModels(ctx); err != nil || len(roles) != 1 || roles[0].Model != "qwen" || roles[0].ProviderID != "prov-1" {
		t.Errorf("chat role after MakeChatModelDefault = %+v, %v", roles, err)
	}
	if err := a.MakeChatModelDefault(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("MakeChatModelDefault(missing) = %v, want ErrNotFound", err)
	}
	if err := a.RemoveChatModel(ctx, llama.ID); err != nil {
		t.Fatalf("RemoveChatModel = %v", err)
	}
	if err := a.RemoveChatModel(ctx, llama.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("RemoveChatModel again = %v, want ErrNotFound", err)
	}

	// Removing a provider takes the models it offered with it.
	if err := a.DeleteAIProvider(ctx, "prov-2"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ChatModel(ctx, other.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("a removed provider's model = %v, want ErrNotFound", err)
	}
	if got := offered(t, a); !sameList(got, []string{"Qwen 3|Fast|default"}) {
		t.Errorf("offered at the end = %q", got)
	}
}

func firstNamed(t *testing.T, a *Admin, name string) ChatModel {
	t.Helper()
	list, err := a.ChatModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("no chat model named %q", name)
	return ChatModel{}
}

func TestChatModelsNeedAnActiveAdmin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov-1", Type: "ollama", Name: "Ollama"}); err != nil {
		t.Fatal(err)
	}
	m, err := a.AddChatModel(ctx, ChatModel{ProviderID: "prov-1", Model: "qwen", Name: "Qwen"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := other.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := offered(t, b); !sameList(got, []string{"Qwen|"}) {
		t.Fatalf("other admin's offered = %q", got)
	}
	if err := b.DisableUser(ctx, tn.UserID()); err != nil {
		t.Fatal(err)
	}
	// An Admin scope made before its user was disabled sees and changes nothing.
	if got := offered(t, a); len(got) != 0 {
		t.Errorf("disabled admin's offered = %q, want none", got)
	}
	if _, err := a.AddChatModel(ctx, ChatModel{ProviderID: "prov-1", Model: "llama", Name: "Llama"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin AddChatModel = %v, want ErrNotFound", err)
	}
	// Not even whether a model is already offered.
	if _, err := a.AddChatModel(ctx, ChatModel{ProviderID: "prov-1", Model: "qwen", Name: "Again"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin AddChatModel of an offered model = %v, want ErrNotFound", err)
	}
	if _, err := a.UpdateChatModel(ctx, ChatModel{ID: m.ID, Name: "X"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin UpdateChatModel = %v, want ErrNotFound", err)
	}
	if err := a.MakeChatModelDefault(ctx, m.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin MakeChatModelDefault = %v, want ErrNotFound", err)
	}
	if err := a.RemoveChatModel(ctx, m.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin RemoveChatModel = %v, want ErrNotFound", err)
	}
	if got := offered(t, b); !sameList(got, []string{"Qwen|"}) {
		t.Errorf("offered after the disabled admin's tries = %q", got)
	}
}

func TestChatModelIDsAreNeverReused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov-1", Type: "ollama", Name: "Ollama"}); err != nil {
		t.Fatal(err)
	}
	first, err := a.AddChatModel(ctx, ChatModel{ProviderID: "prov-1", Model: "qwen", Name: "Qwen"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RemoveChatModel(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	// A stale ID from before the removal names nothing, not the next model.
	next, err := a.AddChatModel(ctx, ChatModel{ProviderID: "prov-1", Model: "llama", Name: "Llama"})
	if err != nil || next.ID == first.ID {
		t.Fatalf("next model = %+v, %v, want a new ID, not %d", next, err, first.ID)
	}
	if _, err := a.ChatModel(ctx, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("stale ID = %v, want ErrNotFound", err)
	}
}

func TestBootstrapOffersTheChatModel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	models := map[string]string{"chat": "demo-chat", "categorize": "demo-chat", "embed": "demo-embed"}
	if _, err := s.BootstrapAIProvider(ctx, AIProvider{ID: "demo", Type: "openai_compatible", Name: "Demo", BaseURL: "http://x/v1"}, models); err != nil {
		t.Fatal(err)
	}
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := offered(t, a); !sameList(got, []string{"demo-chat||default"}) {
		t.Errorf("offered after bootstrap = %q, want only the chat model", got)
	}
}

func TestChatModelsMigrationOffersTheChatRole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 56); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO ai_providers (id, type, name, base_url, created_at, updated_at) VALUES ('prov-1', 'ollama', 'Ollama', 'http://ollama:11434', 1, 1)`,
		`INSERT INTO ai_role_models (role, provider_id, model, updated_at) VALUES ('chat', 'prov-1', 'qwen3:8b', 2)`,
		`INSERT INTO ai_role_models (role, provider_id, model, updated_at) VALUES ('categorize', 'prov-1', 'qwen3:1.7b', 2)`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := offered(t, a); !sameList(got, []string{"qwen3:8b||default"}) {
		t.Errorf("offered after migrating = %q, want the chat role's model only", got)
	}
}

func TestPeoplePickAChatModel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, admin := mustUser(t, s, "plex-a", RoleAdmin)
	_, member := mustUser(t, s, "plex-m", RoleMember)
	if _, err := member.ChatModelPick(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("pick with nothing offered = %v, want ErrNotFound", err)
	}
	a, err := admin.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov-1", Type: "ollama", Name: "Home Ollama", BaseURL: "http://ollama:11434", ContextTokens: 8192}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAIRoleModel(ctx, AIRoleModel{Role: "chat", ProviderID: "prov-1", Model: "llama"}); err != nil {
		t.Fatal(err)
	}
	qwen, err := a.AddChatModel(ctx, ChatModel{ProviderID: "prov-1", Model: "qwen", Name: "Qwen", Note: "Quick"})
	if err != nil {
		t.Fatal(err)
	}

	choices, err := member.ChatModelChoices(ctx)
	if err != nil || len(choices) != 2 {
		t.Fatalf("ChatModelChoices = %+v, %v", choices, err)
	}
	if c := choices[0]; c.Name != "llama" || !c.Default || c.Picked || c.Provider.Name != "Home Ollama" || c.Provider.BaseURL != "http://ollama:11434" || c.Provider.APIKeySealed != nil {
		t.Errorf("first choice = %+v", c)
	}
	if c := choices[1]; c.Name != "Qwen" || c.Note != "Quick" || c.Default || c.Picked {
		t.Errorf("second choice = %+v", c)
	}
	if pick, err := member.ChatModelPick(ctx); err != nil || pick != (ChatPick{ProviderID: "prov-1", Model: "llama", Name: "llama"}) {
		t.Errorf("pick before picking = %+v, %v, want the default", pick, err)
	}

	if err := member.PickChatModel(ctx, qwen.ID); err != nil {
		t.Fatal(err)
	}
	if err := member.PickChatModel(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("PickChatModel(unknown) = %v, want ErrNotFound", err)
	}
	if pick, err := member.ChatModelPick(ctx); err != nil || pick != (ChatPick{ProviderID: "prov-1", Model: "qwen", Name: "Qwen"}) {
		t.Errorf("pick = %+v, %v, want Qwen", pick, err)
	}
	if choices, _ := member.ChatModelChoices(ctx); !choices[1].Picked || choices[0].Picked {
		t.Errorf("choices after picking = %+v", choices)
	}
	// One person's pick is theirs alone.
	if pick, err := admin.ChatModelPick(ctx); err != nil || pick.Model != "llama" {
		t.Errorf("admin's pick = %+v, %v, want the default", pick, err)
	}

	if p, err := s.OfferedChatProvider(ctx, "prov-1", "qwen"); err != nil || p.ContextTokens != 8192 {
		t.Errorf("OfferedChatProvider = %+v, %v", p, err)
	}
	if _, err := s.OfferedChatProvider(ctx, "prov-1", "mistral"); !errors.Is(err, ErrNotFound) {
		t.Errorf("OfferedChatProvider of a model not offered = %v, want ErrNotFound", err)
	}

	// When the admin stops offering the pick, the person is back on the default.
	if err := a.RemoveChatModel(ctx, qwen.ID); err != nil {
		t.Fatal(err)
	}
	if pick, err := member.ChatModelPick(ctx); err != nil || pick.Model != "llama" {
		t.Errorf("pick after removal = %+v, %v, want the default", pick, err)
	}

	// A disabled person sees and picks nothing.
	if err := a.DisableUser(ctx, member.UserID()); err != nil {
		t.Fatal(err)
	}
	if choices, err := member.ChatModelChoices(ctx); err != nil || len(choices) != 0 {
		t.Errorf("disabled ChatModelChoices = %+v, %v", choices, err)
	}
	if err := member.PickChatModel(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled PickChatModel = %v, want ErrNotFound", err)
	}
	if _, err := member.ChatModelPick(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled ChatModelPick = %v, want ErrNotFound", err)
	}
}
