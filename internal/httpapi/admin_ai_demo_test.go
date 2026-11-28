package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// On a demo instance a visitor is the admin, so the model settings are fixed
// to the bundled fake model and no request goes anywhere else (issue #337).
func TestDemoModelSettingsAreFixed(t *testing.T) {
	t.Parallel()
	demoURL, _ := startFakeLLM(t, fakellm.Script{Models: []string{"demo-chat"}})
	var outside atomic.Int64
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		outside.Add(1)
		http.NotFound(w, nil)
	}))
	t.Cleanup(elsewhere.Close)

	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	const base = "/api/v1/admin/model-providers"
	demo := e.createProvider(t, admin, `{"type":"openai_compatible","name":"Demo model","baseUrl":"`+demoURL+`/v1"}`)
	// A provider left from before the settings were fixed, at another host.
	other := e.createProvider(t, admin, `{"type":"ollama","name":"Elsewhere","baseUrl":"`+elsewhere.URL+`"}`)
	if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/chat", `{"providerId":"`+demo+`","model":"demo-chat"}`); code != http.StatusNoContent {
		t.Fatalf("pick chat before the demo fixes it = %d %v", code, out)
	}
	e.aiSettings.FixedBaseURL = demoURL + "/v1"

	if code, out := e.send(t, admin, "GET", base, ""); code != http.StatusOK || out["fixed"] != true {
		t.Errorf("list providers = %d %v, want fixed", code, out)
	}
	for _, r := range []struct{ method, path, body string }{
		{"POST", base, `{"type":"ollama","name":"Mine","baseUrl":"` + elsewhere.URL + `"}`},
		{"PUT", base + "/" + demo, `{"type":"openai_compatible","name":"Demo model","baseUrl":"` + elsewhere.URL + `"}`},
		{"DELETE", base + "/" + other, ""},
		{"PUT", "/api/v1/admin/model-roles/chat", `{"providerId":"` + other + `","model":"llama3.2"}`},
		{"GET", base + "/" + other + "/models", ""},
		{"POST", base + "/" + other + "/test", `{"model":"llama3.2"}`},
	} {
		code, out := e.send(t, admin, r.method, r.path, r.body)
		if code != http.StatusForbidden || !strings.Contains(fmtJSON(out), "the demo's model settings are fixed") {
			t.Errorf("%s %s = %d %v, want 403 saying the settings are fixed", r.method, r.path, code, out)
		}
	}
	if n := outside.Load(); n != 0 {
		t.Errorf("the demo sent %d requests to another host, want none", n)
	}

	// Nothing changed, and the bundled fake still answers.
	_, out := e.send(t, admin, "GET", base, "")
	if ps := out["providers"].([]any); len(ps) != 2 || ps[0].(map[string]any)["baseUrl"] != demoURL+"/v1" {
		t.Errorf("providers after refused changes = %v, want both unchanged", ps)
	}
	_, roles := e.send(t, admin, "GET", "/api/v1/admin/model-roles", "")
	if chat := roles["roles"].([]any)[0].(map[string]any); chat["providerId"] != demo {
		t.Errorf("chat role = %v, want the demo model still", chat)
	}
	code, out := e.send(t, admin, "GET", base+"/"+demo+"/models", "")
	got, _ := json.Marshal(out["models"])
	if code != http.StatusOK || string(got) != `["demo-chat"]` {
		t.Errorf("demo models = %d %v, want the fake's list", code, out)
	}
}
