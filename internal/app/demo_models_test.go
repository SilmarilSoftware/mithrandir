package app

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// A demo on a kept database gets a new fake model port at every start; the
// provider it seeded moves with it, so the fixed settings still reach the fake.
func TestDemoModelFollowsTheFakeAcrossRestarts(t *testing.T) {
	cfg := testConfig(t, true)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	first, stop := startWith(t, cfg, log)
	if err := stop(); err != nil {
		t.Fatalf("first Run: %v", err)
	}

	ctx := context.Background()
	st, err := store.Open(ctx, cfg.Database.Path, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-admin", Username: "admin", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}

	second, stop := startWith(t, cfg, log)
	t.Cleanup(func() { _ = stop() })
	if second.ModelURL == first.ModelURL {
		t.Logf("the fake model got the same port twice (%s); the move is not exercised", first.ModelURL)
	}
	providers, err := a.AIProviders(ctx)
	if err != nil || len(providers) != 1 || providers[0].BaseURL != second.ModelURL+"/v1" {
		t.Fatalf("AIProviders after a restart = %+v, %v; want the one provider at %s/v1", providers, err, second.ModelURL)
	}
	settings := &ai.Settings{FixedBaseURL: second.ModelURL + "/v1"}
	models, err := settings.ListModels(ctx, providers[0])
	if err != nil || len(models) == 0 {
		t.Errorf("ListModels after a restart = %v, %v; want the fake's models", models, err)
	}
}
