package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestGetJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	alice := e.signIn(t, "plex-a", store.RoleAdmin)
	bob := e.signIn(t, "plex-b", store.RoleMember)

	tn, err := e.st.Tenant(ctx, alice.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	run, err := tn.EnqueueJob(ctx, "plex.sync", nil)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := e.st.EnqueueInstanceJob(ctx, "plex.sync.all", nil)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/jobs/" + run.ID

	resp, body := e.do(t, req{method: "GET", path: path, token: alice.Token})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET own job = %d %v, want 200", resp.StatusCode, body)
	}
	job, _ := body["job"].(map[string]any)
	if job["id"] != run.ID || job["type"] != "plex.sync" || job["status"] != "queued" {
		t.Fatalf("GET own job body = %v, want the queued plex.sync run", body)
	}

	if err := e.st.FinishJob(ctx, run.ID, "plex went away"); err != nil {
		t.Fatal(err)
	}
	_, body = e.do(t, req{method: "GET", path: path, token: alice.Token})
	if job, _ := body["job"].(map[string]any); job["status"] != "failed" || job["error"] != "plex went away" {
		t.Fatalf("GET finished job body = %v, want failed with its error", body)
	}

	for name, rq := range map[string]req{
		"another user's job": {method: "GET", path: path, token: bob.Token},
		"an instance job":    {method: "GET", path: "/api/v1/jobs/" + instance.ID, token: alice.Token},
		"an unknown job":     {method: "GET", path: "/api/v1/jobs/nope", token: alice.Token},
	} {
		if got := e.status(t, rq); got != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", name, got)
		}
	}
	if got := e.status(t, req{method: "GET", path: path}); got != http.StatusUnauthorized {
		t.Errorf("GET job without a session = %d, want 401", got)
	}
}
