package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

const testAPIKey = "sk-test-secret-key"

// send is as with a JSON body.
func (e *authEnv) send(t *testing.T, s auth.Started, method, path, body string) (int, map[string]any) {
	t.Helper()
	resp, out := e.do(t, req{method: method, path: path, token: s.Token, origin: testOrigin, csrf: s.CSRFToken, body: body})
	if raw, _ := json.Marshal(out); strings.Contains(string(raw), testAPIKey) {
		t.Errorf("%s %s returned the API key: %s", method, path, raw)
	}
	return resp.StatusCode, out
}

// sealedKey returns the provider's stored key, opened, or "" if none.
func (e *authEnv) sealedKey(t *testing.T, admin auth.Started, id string) string {
	t.Helper()
	ctx := context.Background()
	tn, err := e.st.Tenant(ctx, admin.Session.UserID)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.AIProvider(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if p.APIKeySealed == nil {
		return ""
	}
	if _, err := e.sealer.Open(p.APIKeySealed, ai.APIKeyAD("another-provider")); err == nil {
		t.Error("the sealed key opens for another provider row")
	}
	key, err := e.sealer.Open(p.APIKeySealed, ai.APIKeyAD(id))
	if err != nil {
		t.Fatal(err)
	}
	return string(key)
}

func TestModelProviderRoutesHiddenFromMembers(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	member := e.signIn(t, "plex-member", store.RoleMember)
	code, created := e.send(t, admin, "POST", "/api/v1/admin/model-providers", `{"type":"anthropic","name":"Claude","apiKey":"`+testAPIKey+`"}`)
	if code != http.StatusCreated {
		t.Fatalf("create = %d %v", code, created)
	}
	id, _ := created["id"].(string)
	body := `{"type":"anthropic","name":"Mine"}`
	for _, r := range []struct{ method, path, body string }{
		{"GET", "/api/v1/admin/model-providers", ""},
		{"POST", "/api/v1/admin/model-providers", body},
		{"PUT", "/api/v1/admin/model-providers/" + id, body},
		{"DELETE", "/api/v1/admin/model-providers/" + id, ""},
		{"GET", "/api/v1/admin/model-roles", ""},
		{"PUT", "/api/v1/admin/model-roles/chat", `{"providerId":"` + id + `","model":"m"}`},
	} {
		if got, out := e.send(t, member, r.method, r.path, r.body); got != http.StatusNotFound {
			t.Errorf("member %s %s = %d %v, want 404", r.method, r.path, got, out)
		}
	}
	if _, out := e.send(t, admin, "GET", "/api/v1/admin/model-providers", ""); len(out["providers"].([]any)) != 1 {
		t.Errorf("providers after member requests = %v, want the one admin's provider unchanged", out)
	}
}

func TestModelProvidersAndRoles(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	const base = "/api/v1/admin/model-providers"

	code, p := e.send(t, admin, "POST", base, `{"type":"openai_compatible","name":"OpenRouter","baseUrl":"https://openrouter.ai/api/v1",
		"apiKey":"`+testAPIKey+`","capabilities":{"tools":true,"jsonSchema":true,"streaming":true,"contextTokens":128000}}`)
	if code != http.StatusCreated || p["apiKeySet"] != true || p["capabilities"].(map[string]any)["contextTokens"] != 128000.0 {
		t.Fatalf("create = %d %v", code, p)
	}
	id := p["id"].(string)
	if got := e.sealedKey(t, admin, id); got != testAPIKey {
		t.Errorf("stored key = %q, want the sealed key", got)
	}

	for _, bad := range []string{
		`{"type":"ollama","name":"No URL"}`,
		`{"type":"ollama","name":"Bad URL","baseUrl":"file:///etc/passwd"}`,
		`{"type":"ollama","name":"Creds","baseUrl":"http://u:p@ollama:11434"}`,
		`{"type":"bedrock","name":"Unknown"}`,
		`{"type":"anthropic","name":"   "}`,
	} {
		if code, out := e.send(t, admin, "POST", base, bad); code != http.StatusUnprocessableEntity {
			t.Errorf("create %s = %d %v, want 422", bad, code, out)
		}
	}

	// Updating without a key keeps it; an empty key removes it.
	code, p = e.send(t, admin, "PUT", base+"/"+id, `{"type":"openai_compatible","name":"Renamed","baseUrl":"https://openrouter.ai/api/v1"}`)
	if code != http.StatusOK || p["name"] != "Renamed" || p["apiKeySet"] != true || e.sealedKey(t, admin, id) != testAPIKey {
		t.Fatalf("update keeping the key = %d %v", code, p)
	}
	code, p = e.send(t, admin, "PUT", base+"/"+id, `{"type":"openai_compatible","name":"Renamed","baseUrl":"https://openrouter.ai/api/v1","apiKey":""}`)
	if code != http.StatusOK || p["apiKeySet"] != false || e.sealedKey(t, admin, id) != "" {
		t.Fatalf("update removing the key = %d %v", code, p)
	}
	if code, _ := e.send(t, admin, "PUT", base+"/missing", `{"type":"anthropic","name":"X"}`); code != http.StatusNotFound {
		t.Errorf("update unknown provider = %d, want 404", code)
	}

	if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/chat", `{"providerId":"`+id+`","model":"qwen3:8b"}`); code != http.StatusNoContent {
		t.Fatalf("set chat role = %d %v", code, out)
	}
	if code, _ := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/embed", `{"providerId":"missing","model":"e"}`); code != http.StatusNotFound {
		t.Errorf("set role to an unknown provider = %d, want 404", code)
	}
	_, claude := e.send(t, admin, "POST", base, `{"type":"anthropic","name":"Claude","apiKey":"k"}`)
	if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/embed", `{"providerId":"`+claude["id"].(string)+`","model":"claude-opus"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("set embed to Anthropic = %d %v, want 422: it has no embedding models", code, out)
	}
	if code, _ := e.send(t, admin, "DELETE", base+"/"+claude["id"].(string), ""); code != http.StatusNoContent {
		t.Errorf("delete the Anthropic provider = %d, want 204", code)
	}
	if code, _ := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/vision", `{"providerId":"`+id+`","model":"m"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("set unknown role = %d, want 422", code)
	}
	_, roles := e.send(t, admin, "GET", "/api/v1/admin/model-roles", "")
	want := `[{"model":"qwen3:8b","providerId":"` + id + `","role":"chat"},{"model":null,"providerId":null,"role":"categorize"},{"model":null,"providerId":null,"role":"embed"}]`
	if got, _ := json.Marshal(roles["roles"]); string(got) != want {
		t.Errorf("roles = %s, want %s", got, want)
	}

	if code, _ := e.send(t, admin, "DELETE", base+"/"+id, ""); code != http.StatusConflict {
		t.Errorf("delete a provider in use = %d, want 409", code)
	}
	if code, _ := e.send(t, admin, "DELETE", base+"/missing", ""); code != http.StatusNotFound {
		t.Errorf("delete unknown provider = %d, want 404", code)
	}
	_, spare := e.send(t, admin, "POST", base, `{"type":"google","name":"Gemini"}`)
	if code, _ := e.send(t, admin, "DELETE", base+"/"+spare["id"].(string), ""); code != http.StatusNoContent {
		t.Errorf("delete an unused provider = %d, want 204", code)
	}
	if _, out := e.send(t, admin, "GET", base, ""); len(out["providers"].([]any)) != 1 {
		t.Errorf("providers after delete = %v, want one", out)
	}
}

func TestBuiltinProviderOnlyEmbeds(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	const base = "/api/v1/admin/model-providers"

	for _, bad := range []string{
		`{"type":"builtin","name":"Built in","baseUrl":"http://localhost:11434"}`,
		`{"type":"builtin","name":"Built in","apiKey":"k"}`,
	} {
		if code, out := e.send(t, admin, "POST", base, bad); code != http.StatusUnprocessableEntity {
			t.Errorf("create %s = %d %v, want 422: builtin takes no URL or key", bad, code, out)
		}
	}
	code, p := e.send(t, admin, "POST", base, `{"type":"builtin","name":"Built in"}`)
	if code != http.StatusCreated || p["type"] != "builtin" {
		t.Fatalf("create builtin = %d %v", code, p)
	}
	id := p["id"].(string)
	for _, role := range []string{"chat", "categorize"} {
		if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/"+role, `{"providerId":"`+id+`","model":"`+ai.BuiltinEmbedModel+`"}`); code != http.StatusUnprocessableEntity {
			t.Errorf("set %s to builtin = %d %v, want 422: it only embeds", role, code, out)
		}
	}
	if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/embed", `{"providerId":"`+id+`","model":"`+ai.BuiltinEmbedModel+`"}`); code != http.StatusNoContent {
		t.Errorf("set embed to builtin = %d %v, want 204", code, out)
	}
	if code, out := e.send(t, admin, "POST", base+"/"+id+"/test", `{"model":"`+ai.BuiltinEmbedModel+`"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("test the builtin provider = %d %v, want 422: it has no chat model", code, out)
	}
	if code, out := e.send(t, admin, "GET", base+"/"+id+"/models", ""); code != http.StatusOK || !strings.Contains(fmtJSON(out), `"`+ai.BuiltinEmbedModel+`"`) {
		t.Errorf("list builtin models = %d %v, want %s", code, out, ai.BuiltinEmbedModel)
	}
}

func fmtJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
