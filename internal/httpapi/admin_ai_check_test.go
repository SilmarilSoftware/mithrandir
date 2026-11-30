package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// startFakeLLM serves script and records the Authorization header of every
// request. The test fails if the script is not used up exactly.
func startFakeLLM(t *testing.T, script fakellm.Script) (url string, auths func() []string) {
	t.Helper()
	f := fakellm.New(script)
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization")+r.Header.Get("X-Api-Key"))
		mu.Unlock()
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		srv.Close()
		if err := f.AssertDone(); err != nil {
			t.Error(err)
		}
	})
	return srv.URL, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), seen...) }
}

func toolCall(name, args string) fakellm.Step {
	return fakellm.Step{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: name, Arguments: json.RawMessage(args)}}}}
}

func textReply(text string) fakellm.Step { return fakellm.Step{Reply: fakellm.Reply{Text: text}} }

func (e *authEnv) createProvider(t *testing.T, s auth.Started, body string) string {
	t.Helper()
	code, p := e.send(t, s, "POST", "/api/v1/admin/model-providers", body)
	if code != http.StatusCreated {
		t.Fatalf("create provider = %d %v", code, p)
	}
	return p["id"].(string)
}

func TestTestModelProvider(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		steps      []fakellm.Step
		jsonSchema bool
		wantTools  bool
		wantSchema bool
	}{
		{
			name:  "passes both checks",
			steps: []fakellm.Step{toolCall("add", `{"a":2,"b":3}`), textReply("It is 5."), textReply(`{"sum":5}`)},
			// The host enforces the schema natively.
			jsonSchema: true, wantTools: true, wantSchema: true,
		},
		{
			name:      "fails the tool call",
			steps:     []fakellm.Step{textReply("2 plus 3 is 5."), textReply(`{"sum":5}`)},
			wantTools: false, wantSchema: true,
		},
		{
			name:      "fails the schema call",
			steps:     []fakellm.Step{toolCall("add", `{"a":2,"b":3}`), textReply("5"), textReply("The answer is five.")},
			wantTools: true, wantSchema: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for i := range tc.steps {
				tc.steps[i].Expect.Model = "fake-chat"
			}
			url, auths := startFakeLLM(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: tc.steps})
			e := newAuthEnv(t, testOrigin)
			admin := e.signIn(t, "plex-admin", store.RoleAdmin)
			caps := `{"tools":false,"jsonSchema":false,"streaming":false,"contextTokens":0}`
			if tc.jsonSchema {
				caps = `{"tools":false,"jsonSchema":true,"streaming":false,"contextTokens":0}`
			}
			id := e.createProvider(t, admin, `{"type":"openai_compatible","name":"Fake","baseUrl":"`+url+`/v1","apiKey":"`+testAPIKey+`","capabilities":`+caps+`}`)

			code, out := e.send(t, admin, "POST", "/api/v1/admin/model-providers/"+id+"/test", `{"model":"fake-chat"}`)
			if code != http.StatusOK {
				t.Fatalf("test = %d %v", code, out)
			}
			for key, want := range map[string]bool{"tools": tc.wantTools, "structuredOutput": tc.wantSchema} {
				r := out[key].(map[string]any)
				if r["ok"] != want {
					t.Errorf("%s = %v, want ok %v", key, r, want)
				}
				if msg, _ := r["error"].(string); want == (msg != "") {
					t.Errorf("%s error = %q, want a reason only when it fails", key, msg)
				}
			}
			for _, a := range auths() {
				if a != "Bearer "+testAPIKey {
					t.Errorf("host got Authorization %q, want the stored key", a)
				}
			}
		})
	}
}

func TestListProviderModels(t *testing.T) {
	t.Parallel()
	url, auths := startFakeLLM(t, fakellm.Script{Models: []string{"qwen3:8b", "llama3.2"}})
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	const base = "/api/v1/admin/model-providers/"

	for _, tc := range []struct{ name, body, wantAuth string }{
		{"openai compatible", `{"type":"openai_compatible","name":"OAI","baseUrl":"` + url + `/v1","apiKey":"` + testAPIKey + `"}`, "Bearer " + testAPIKey},
		{"ollama", `{"type":"ollama","name":"Ollama","baseUrl":"` + url + `"}`, ""},
		{"anthropic", `{"type":"anthropic","name":"Claude","baseUrl":"` + url + `","apiKey":"` + testAPIKey + `"}`, testAPIKey},
	} {
		id := e.createProvider(t, admin, tc.body)
		code, out := e.send(t, admin, "GET", base+id+"/models", "")
		got, _ := json.Marshal(out["models"])
		if code != http.StatusOK || out["listable"] != true || string(got) != `["llama3.2","qwen3:8b"]` {
			t.Errorf("%s models = %d %v", tc.name, code, out)
		}
		if c, ok := out["capabilities"].(map[string]any); ok && len(c) != 0 {
			t.Errorf("%s reported capabilities %v for a host that reports none", tc.name, c)
		}
		if a := auths(); len(a) == 0 || a[len(a)-1] != tc.wantAuth {
			t.Errorf("%s: host got credentials %q, want %q", tc.name, a, tc.wantAuth)
		}
	}

	google := e.createProvider(t, admin, `{"type":"google","name":"Gemini"}`)
	if code, out := e.send(t, admin, "GET", base+google+"/models", ""); code != http.StatusOK || out["listable"] != false || len(out["models"].([]any)) != 0 {
		t.Errorf("google models = %d %v, want an empty unlistable list", code, out)
	}
	if code, out := e.send(t, admin, "POST", base+google+"/test", `{"model":"gemini-2.5-flash"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("test google = %d %v, want 422 until it is supported", code, out)
	}

	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	gone := e.createProvider(t, admin, `{"type":"ollama","name":"Gone","baseUrl":"`+down.URL+`"}`)
	if code, out := e.send(t, admin, "GET", base+gone+"/models", ""); code != http.StatusBadGateway {
		t.Errorf("models from a host that is down = %d %v, want 502", code, out)
	}
}

// A host that rejects the key gets a short, mapped reason in the API; its
// own error, with the request ID and raw body, stays in the server log.
func TestProviderChecksMapHostErrors(t *testing.T) {
	t.Parallel()
	const raw = `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"},"request_id":"req_011secret"}`
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, raw)
	}))
	t.Cleanup(host.Close)
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	id := e.createProvider(t, admin, `{"type":"anthropic","name":"Anthropic","baseUrl":"`+host.URL+`","apiKey":"`+testAPIKey+`"}`)
	const base = "/api/v1/admin/model-providers/"

	code, out := e.send(t, admin, "POST", base+id+"/test", `{"model":"claude-x"}`)
	if code != http.StatusOK {
		t.Fatalf("test = %d %v", code, out)
	}
	for _, key := range []string{"tools", "structuredOutput"} {
		r := out[key].(map[string]any)
		if r["ok"] != false || r["kind"] != "auth" || r["error"] != "Anthropic rejected the API key. Check it in the provider." {
			t.Errorf("%s = %v, want the mapped auth failure", key, r)
		}
	}
	code, list := e.send(t, admin, "GET", base+id+"/models", "")
	if code != http.StatusBadGateway || list["detail"] != "Couldn't load Anthropic's model list (the key was rejected)." {
		t.Errorf("models = %d %v, want 502 with the mapped reason", code, list)
	}
	for _, got := range []map[string]any{out, list} {
		b, _ := json.Marshal(got)
		if strings.Contains(string(b), "req_011secret") || strings.Contains(string(b), "x-api-key") || strings.Contains(string(b), "401") {
			t.Errorf("the API returned the host's raw error: %s", b)
		}
	}
}

func TestProviderCheckRoutesHiddenFromMembers(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	member := e.signIn(t, "plex-member", store.RoleMember)
	id := e.createProvider(t, admin, `{"type":"ollama","name":"Ollama","baseUrl":"http://ollama.invalid:11434"}`)
	for _, s := range []struct {
		who  auth.Started
		path string
	}{{member, id}, {admin, "missing"}} {
		if code, out := e.send(t, s.who, "GET", "/api/v1/admin/model-providers/"+s.path+"/models", ""); code != http.StatusNotFound {
			t.Errorf("models %s = %d %v, want 404", s.path, code, out)
		}
		if code, out := e.send(t, s.who, "POST", "/api/v1/admin/model-providers/"+s.path+"/test", `{"model":"m"}`); code != http.StatusNotFound {
			t.Errorf("test %s = %d %v, want 404", s.path, code, out)
		}
	}
}

func TestModelProviderPresets(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	member := e.signIn(t, "plex-member", store.RoleMember)
	const path = "/api/v1/admin/model-provider-presets"

	code, out := e.send(t, admin, "GET", path, "")
	if code != http.StatusOK {
		t.Fatalf("presets = %d %v", code, out)
	}
	byID := map[string]map[string]any{}
	for _, p := range out["presets"].([]any) {
		p := p.(map[string]any)
		byID[p["id"].(string)] = p
	}
	for id, want := range map[string]map[string]any{
		"openai":     {"type": "openai_compatible", "baseUrl": "https://api.openai.com/v1", "authHeader": "Authorization: Bearer", "modelList": "openai", "supported": true},
		"openrouter": {"type": "openai_compatible", "baseUrl": "https://openrouter.ai/api/v1", "authHeader": "Authorization: Bearer", "modelList": "openai", "supported": true},
		"anthropic":  {"type": "anthropic", "baseUrl": "https://api.anthropic.com", "authHeader": "X-Api-Key", "modelList": "anthropic", "keyRequired": true, "supported": true},
		"ollama":     {"type": "ollama", "keyRequired": false, "supported": true},
		"google":     {"type": "google", "modelList": "none", "supported": false},
		"voyage":     {"type": "openai_compatible", "baseUrl": "https://api.voyageai.com/v1", "authHeader": "Authorization: Bearer", "modelList": "none", "keyRequired": true, "supported": true, "suggestedModel": "voyage-4-lite"},
	} {
		for k, v := range want {
			if byID[id][k] != v {
				t.Errorf("preset %s %s = %v, want %v", id, k, byID[id][k], v)
			}
		}
	}

	// Each preset carries the capability flags to fill in.
	if caps, ok := byID["anthropic"]["capabilities"].(map[string]any); !ok || caps["tools"] != true || caps["contextTokens"] != float64(200000) {
		t.Errorf("anthropic capabilities = %v, want tools and a 200k context", byID["anthropic"]["capabilities"])
	}

	// Each preset suggests a model per job; Ollama's depend on the hardware tier.
	if s, _ := json.Marshal(byID["anthropic"]["suggested"]); string(s) != `{"categorize":"claude-haiku-5-5","chat":"claude-sonnet-5-5"}` {
		t.Errorf("anthropic suggested = %s, want Haiku for Categorize and Sonnet for Chat", s)
	}
	if _, ok := byID["anthropic"]["tiers"]; ok {
		t.Errorf("anthropic tiers = %v, want none", byID["anthropic"]["tiers"])
	}
	if s, _ := json.Marshal(byID["ollama"]["suggested"]); string(s) != `{"embed":"embeddinggemma"}` {
		t.Errorf("ollama suggested = %s, want only the Embed every tier shares", s)
	}
	tiers, _ := byID["ollama"]["tiers"].([]any)
	if len(tiers) != 3 {
		t.Fatalf("ollama tiers = %v, want basic, standard and large", byID["ollama"]["tiers"])
	}
	basic, standard := tiers[0].(map[string]any), tiers[1].(map[string]any)
	if basic["id"] != "basic" || basic["contextTokens"] != float64(4096) || basic["suggested"].(map[string]any)["chat"] != "qwen3:1.7b" {
		t.Errorf("ollama basic tier = %v, want a 4k context suggesting qwen3:1.7b", basic)
	}
	if standard["id"] != "standard" || standard["contextTokens"] != float64(8192) || standard["suggested"].(map[string]any)["categorize"] != "qwen3:4b" {
		t.Errorf("ollama standard tier = %v, want an 8k context suggesting qwen3:4b", standard)
	}

	// A preset fills in a provider an admin can save with just a key.
	or := byID["openrouter"]
	body, _ := json.Marshal(map[string]any{"type": or["type"], "name": or["name"], "baseUrl": or["baseUrl"], "apiKey": testAPIKey})
	e.createProvider(t, admin, string(body))

	if code, out := e.send(t, member, "GET", path, ""); code != http.StatusNotFound {
		t.Errorf("member presets = %d %v, want 404", code, out)
	}

	// Voyage is offered for Embed only; the others leave roles out.
	if got, _ := json.Marshal(byID["voyage"]["roles"]); string(got) != `["embed"]` {
		t.Errorf("voyage roles = %s, want [\"embed\"]", got)
	}
	if r, ok := byID["openai"]["roles"]; ok {
		t.Errorf("openai roles = %v, want none (every role)", r)
	}
}

func TestVoyageProviderServesEmbedOnly(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	// Saved from the preset. Nothing here calls Voyage.
	id := e.createProvider(t, admin, `{"type":"openai_compatible","name":"Voyage AI","baseUrl":"https://api.voyageai.com/v1","apiKey":"`+testAPIKey+`"}`)

	code, out := e.send(t, admin, "GET", "/api/v1/admin/model-providers/"+id+"/models", "")
	if code != http.StatusOK || out["listable"] != false || len(out["models"].([]any)) != 0 || out["suggested"] != "voyage-4-lite" {
		t.Errorf("voyage models = %d %v, want an unlistable list suggesting voyage-4-lite", code, out)
	}

	_, list := e.send(t, admin, "GET", "/api/v1/admin/model-providers", "")
	for _, p := range list["providers"].([]any) {
		if p := p.(map[string]any); p["id"] == id {
			if got, _ := json.Marshal(p["roles"]); string(got) != `["embed"]` {
				t.Errorf("voyage provider roles = %s, want [\"embed\"]", got)
			}
		}
	}

	for _, role := range []string{"chat", "categorize"} {
		if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/"+role, `{"providerId":"`+id+`","model":"voyage-4-lite"}`); code != http.StatusUnprocessableEntity {
			t.Errorf("pick voyage for %s = %d %v, want 422", role, code, out)
		}
	}
	if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/embed", `{"providerId":"`+id+`","model":"voyage-4-lite"}`); code != http.StatusNoContent {
		t.Errorf("pick voyage for embed = %d %v, want 204", code, out)
	}
}

func TestListProviderModelsReportedCapabilities(t *testing.T) {
	t.Parallel()
	recorded, err := os.ReadFile("../../testdata/providers/openrouter/models.json")
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" || r.Header.Get("Authorization") != "Bearer "+testAPIKey {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(recorded)
	}))
	t.Cleanup(host.Close)
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	id := e.createProvider(t, admin, `{"type":"openai_compatible","name":"OpenRouter","baseUrl":"`+host.URL+`/api/v1","apiKey":"`+testAPIKey+`"}`)

	code, out := e.send(t, admin, "GET", "/api/v1/admin/model-providers/"+id+"/models", "")
	if code != http.StatusOK || out["listable"] != true {
		t.Fatalf("models = %d %v", code, out)
	}
	got, _ := json.Marshal(out["capabilities"])
	const want = `{"meta-llama/llama-3.2-3b-instruct":{"contextTokens":131072,"jsonSchema":false,"streaming":false,"tools":true},` +
		`"qwen/qwen3-8b":{"contextTokens":40960,"jsonSchema":true,"streaming":false,"tools":true},` +
		`"sao10k/l3-euryale-70b":{"contextTokens":8192,"jsonSchema":false,"streaming":false,"tools":false}}`
	if string(got) != want {
		t.Errorf("capabilities = %s\nwant %s", got, want)
	}
}
