package ai

import (
	"context"
	"errors"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// roleUsage picks one provider for every role.
type roleUsage struct {
	fakeUsage
	p store.AIProvider
}

func (r *roleUsage) AIRoleProvider(context.Context, string) (store.AIProvider, string, error) {
	return r.p, "m", nil
}

// Fixed settings (demo mode) refuse changes and any host but the fixed one,
// before any request is made.
func TestFixedSettings(t *testing.T) {
	ctx := context.Background()
	const fixed = "http://127.0.0.1:9/v1"
	elsewhere := store.AIProvider{ID: "p", Type: TypeOllama, BaseURL: "http://10.0.0.5:11434"}
	cloud := store.AIProvider{ID: "c", Type: TypeAnthropic}
	s := &Settings{FixedBaseURL: fixed, Usage: &roleUsage{p: elsewhere}}

	if _, err := s.CreateProvider(ctx, nil, ProviderSettings{Type: TypeOllama, Name: "x", BaseURL: fixed}); !errors.Is(err, ErrSettingsFixed) {
		t.Errorf("create = %v, want ErrSettingsFixed", err)
	}
	if _, err := s.UpdateProvider(ctx, nil, "p", ProviderSettings{Type: TypeOllama, Name: "x", BaseURL: fixed}); !errors.Is(err, ErrSettingsFixed) {
		t.Errorf("update = %v, want ErrSettingsFixed", err)
	}
	for _, p := range []store.AIProvider{elsewhere, cloud} {
		if _, err := s.Connect(ctx, p); !errors.Is(err, ErrSettingsFixed) {
			t.Errorf("connect %s = %v, want ErrSettingsFixed", p.Type, err)
		}
		if _, err := s.ListModels(ctx, p); !errors.Is(err, ErrSettingsFixed) {
			t.Errorf("list %s = %v, want ErrSettingsFixed", p.Type, err)
		}
	}
	if _, err := s.RoleModel(ctx, ModelRoleChat); !errors.Is(err, ErrSettingsFixed) {
		t.Errorf("chat model = %v, want ErrSettingsFixed", err)
	}
	if _, err := s.RoleEmbedModel(ctx); !errors.Is(err, ErrSettingsFixed) {
		t.Errorf("embed model = %v, want ErrSettingsFixed", err)
	}
	if _, err := s.Connect(ctx, store.AIProvider{ID: "d", Type: TypeOpenAICompatible, BaseURL: fixed}); err != nil {
		t.Errorf("connect to the fixed host = %v, want a client", err)
	}
	if (&Settings{}).Fixed() || (*Settings)(nil).Fixed() {
		t.Error("settings without a fixed URL report fixed")
	}
}
