package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

const chatModelsPath = "/api/v1/admin/chat-models"

// chatModelNames lists the offered chat models as "name|note|default".
func (e *authEnv) chatModelNames(t *testing.T, admin auth.Started) []string {
	t.Helper()
	code, out := e.send(t, admin, "GET", chatModelsPath, "")
	if code != http.StatusOK {
		t.Fatalf("list chat models = %d %v", code, out)
	}
	var names []string
	for _, m := range out["models"].([]any) {
		m := m.(map[string]any)
		s := fmt.Sprintf("%s|%s", m["name"], m["note"])
		if m["default"] == true {
			s += "|default"
		}
		names = append(names, s)
	}
	return names
}

func TestChatModelsAnAdminOffers(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	ollama := e.createProvider(t, admin, `{"type":"ollama","name":"Ollama","baseUrl":"http://ollama:11434"}`)
	claude := e.createProvider(t, admin, `{"type":"anthropic","name":"Claude","apiKey":"`+testAPIKey+`"}`)
	builtin := e.createProvider(t, admin, `{"type":"builtin","name":"Built in"}`)

	// The chat role's model is offered, and is the default.
	if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/chat", `{"providerId":"`+ollama+`","model":"qwen3:8b"}`); code != http.StatusNoContent {
		t.Fatalf("set chat role = %d %v", code, out)
	}
	if got := e.chatModelNames(t, admin); fmt.Sprint(got) != "[qwen3:8b||default]" {
		t.Fatalf("offered = %q", got)
	}

	code, sonnet := e.send(t, admin, "POST", chatModelsPath, `{"providerId":"`+claude+`","model":"claude-sonnet-5-5","name":"  Claude Sonnet ","note":" Best answers "}`)
	if code != http.StatusCreated || sonnet["name"] != "Claude Sonnet" || sonnet["note"] != "Best answers" || sonnet["default"] != false || sonnet["providerId"] != claude || sonnet["local"] != false {
		t.Fatalf("add = %d %v", code, sonnet)
	}
	id := fmt.Sprint(sonnet["id"])
	for _, bad := range []struct {
		body string
		want int
	}{
		{`{"providerId":"` + claude + `","model":"claude-sonnet-5-5","name":"Again"}`, http.StatusConflict},
		{`{"providerId":"missing","model":"m","name":"M"}`, http.StatusNotFound},
		{`{"providerId":"` + builtin + `","model":"granite","name":"Granite"}`, http.StatusUnprocessableEntity},
		{`{"providerId":"` + claude + `","model":"claude-haiku","name":"   "}`, http.StatusUnprocessableEntity},
		{`{"providerId":"` + claude + `","model":"   ","name":"Haiku"}`, http.StatusUnprocessableEntity},
		{`{"providerId":"` + claude + `","model":"claude-haiku","name":"` + strings.Repeat("x", 61) + `"}`, http.StatusUnprocessableEntity},
	} {
		if code, out := e.send(t, admin, "POST", chatModelsPath, bad.body); code != bad.want {
			t.Errorf("add %s = %d %v, want %d", bad.body, code, out, bad.want)
		}
	}

	// Ollama on a LAN name runs locally; Anthropic's cloud does not.
	_, list := e.send(t, admin, "GET", chatModelsPath, "")
	for _, m := range list["models"].([]any) {
		m := m.(map[string]any)
		if want := m["providerId"] == ollama; m["local"] != want {
			t.Errorf("%s local = %v, want %v", m["name"], m["local"], want)
		}
	}

	if code, out := e.send(t, admin, "PUT", chatModelsPath+"/"+id, `{"name":"Sonnet","note":""}`); code != http.StatusOK || out["name"] != "Sonnet" || out["note"] != "" || out["local"] != false {
		t.Errorf("rename = %d %v", code, out)
	}
	if code, _ := e.send(t, admin, "PUT", chatModelsPath+"/999", `{"name":"X"}`); code != http.StatusNotFound {
		t.Errorf("rename unknown = %d, want 404", code)
	}

	// The default cannot be removed until another model is the default.
	qwen := e.chatModelID(t, admin, "qwen3:8b")
	if code, _ := e.send(t, admin, "DELETE", chatModelsPath+"/"+qwen, ""); code != http.StatusConflict {
		t.Errorf("remove the default = %d, want 409", code)
	}
	if code, out := e.send(t, admin, "PUT", chatModelsPath+"/"+id+"/default", ""); code != http.StatusNoContent {
		t.Fatalf("make default = %d %v", code, out)
	}
	if code, _ := e.send(t, admin, "PUT", chatModelsPath+"/999/default", ""); code != http.StatusNotFound {
		t.Errorf("make unknown default = %d, want 404", code)
	}
	_, roles := e.send(t, admin, "GET", "/api/v1/admin/model-roles", "")
	if chat := roles["roles"].([]any)[0].(map[string]any); chat["providerId"] != claude || chat["model"] != "claude-sonnet-5-5" {
		t.Errorf("chat role after make default = %v", chat)
	}
	if code, _ := e.send(t, admin, "DELETE", chatModelsPath+"/"+qwen, ""); code != http.StatusNoContent {
		t.Errorf("remove = %d, want 204", code)
	}
	if code, _ := e.send(t, admin, "DELETE", chatModelsPath+"/"+qwen, ""); code != http.StatusNotFound {
		t.Errorf("remove again = %d, want 404", code)
	}

	// Removing a provider removes the chat models it offered.
	if code, _ := e.send(t, admin, "POST", chatModelsPath, `{"providerId":"`+ollama+`","model":"llama3.2","name":"Llama"}`); code != http.StatusCreated {
		t.Fatalf("add Llama = %d", code)
	}
	if code, _ := e.send(t, admin, "DELETE", "/api/v1/admin/model-providers/"+ollama, ""); code != http.StatusNoContent {
		t.Fatalf("delete Ollama = %d", code)
	}
	if got := e.chatModelNames(t, admin); fmt.Sprint(got) != "[Sonnet||default]" {
		t.Errorf("offered at the end = %q", got)
	}
}

func (e *authEnv) chatModelID(t *testing.T, admin auth.Started, name string) string {
	t.Helper()
	_, out := e.send(t, admin, "GET", chatModelsPath, "")
	for _, m := range out["models"].([]any) {
		if m := m.(map[string]any); m["name"] == name {
			return fmt.Sprint(m["id"])
		}
	}
	t.Fatalf("no chat model named %q in %v", name, out)
	return ""
}

func TestChatModelRoutesHiddenFromMembers(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	member := e.signIn(t, "plex-member", store.RoleMember)
	ollama := e.createProvider(t, admin, `{"type":"ollama","name":"Ollama","baseUrl":"http://ollama:11434"}`)
	code, m := e.send(t, admin, "POST", chatModelsPath, `{"providerId":"`+ollama+`","model":"qwen3:8b","name":"Qwen"}`)
	if code != http.StatusCreated {
		t.Fatalf("add = %d %v", code, m)
	}
	id := fmt.Sprint(m["id"])
	for _, r := range []struct{ method, path, body string }{
		{"GET", chatModelsPath, ""},
		{"POST", chatModelsPath, `{"providerId":"` + ollama + `","model":"llama3.2","name":"Llama"}`},
		{"PUT", chatModelsPath + "/" + id, `{"name":"Mine"}`},
		{"DELETE", chatModelsPath + "/" + id, ""},
		{"PUT", chatModelsPath + "/" + id + "/default", ""},
	} {
		if got, out := e.send(t, member, r.method, r.path, r.body); got != http.StatusNotFound {
			t.Errorf("member %s %s = %d %v, want 404", r.method, r.path, got, out)
		}
	}
	if got := e.chatModelNames(t, admin); fmt.Sprint(got) != "[Qwen|]" {
		t.Errorf("offered after member requests = %q, want unchanged", got)
	}
}

func TestDemoChatModelsAreFixed(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	demo := e.createProvider(t, admin, `{"type":"openai_compatible","name":"Demo model","baseUrl":"http://127.0.0.1:9/v1"}`)
	if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/chat", `{"providerId":"`+demo+`","model":"demo-chat"}`); code != http.StatusNoContent {
		t.Fatalf("pick chat = %d %v", code, out)
	}
	e.aiSettings.FixedBaseURL = "http://127.0.0.1:9/v1"
	id := e.chatModelID(t, admin, "demo-chat")
	for _, r := range []struct{ method, path, body string }{
		{"POST", chatModelsPath, `{"providerId":"` + demo + `","model":"other","name":"Other"}`},
		{"PUT", chatModelsPath + "/" + id, `{"name":"Mine"}`},
		{"DELETE", chatModelsPath + "/" + id, ""},
		{"PUT", chatModelsPath + "/" + id + "/default", ""},
	} {
		if code, out := e.send(t, admin, r.method, r.path, r.body); code != http.StatusForbidden || !strings.Contains(fmtJSON(out), "the demo's model settings are fixed") {
			t.Errorf("%s %s = %d %v, want 403 saying the settings are fixed", r.method, r.path, code, out)
		}
	}
	if got := e.chatModelNames(t, admin); fmt.Sprint(got) != "[demo-chat||default]" {
		t.Errorf("offered on the demo = %q", got)
	}
}
