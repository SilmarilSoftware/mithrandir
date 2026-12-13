package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// A key only ever goes to the host it was entered for.
func TestProviderKeyStaysWithItsHost(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	const base = "/api/v1/admin/model-providers/"
	oai := e.createProvider(t, admin, `{"type":"openai_compatible","name":"OpenRouter","baseUrl":"https://openrouter.ai/api/v1","apiKey":"`+testAPIKey+`"}`)
	claude := e.createProvider(t, admin, `{"type":"anthropic","name":"Claude","apiKey":"`+testAPIKey+`"}`)

	for _, tc := range []struct {
		name, id, body string
		keep           bool
	}{
		{"same host, another path", oai, `{"type":"openai_compatible","name":"OR","baseUrl":"https://OpenRouter.ai:443/api/v2/"}`, true},
		{"Anthropic's default endpoint written out", claude, `{"type":"anthropic","name":"Claude","baseUrl":"https://api.anthropic.com"}`, true},
		{"another scheme", oai, `{"type":"openai_compatible","name":"OR","baseUrl":"http://openrouter.ai/api/v1"}`, false},
		{"another port", claude, `{"type":"anthropic","name":"Claude","baseUrl":"https://api.anthropic.com:8443"}`, false},
	} {
		code, p := e.send(t, admin, "PUT", base+tc.id, tc.body)
		if code != http.StatusOK || p["apiKeySet"] != tc.keep || (e.sealedKey(t, admin, tc.id) == testAPIKey) != tc.keep {
			t.Errorf("%s: update = %d %v, want key kept %v", tc.name, code, p, tc.keep)
		}
	}

	// Another host with a key in the body stores that key.
	code, p := e.send(t, admin, "PUT", base+oai, `{"type":"openai_compatible","name":"Local","baseUrl":"http://ollama.lan:11434/v1","apiKey":"local-key"}`)
	if code != http.StatusOK || p["apiKeySet"] != true || e.sealedKey(t, admin, oai) != "local-key" {
		t.Errorf("update with a new host and key = %d %v", code, p)
	}
	code, p = e.send(t, admin, "PUT", base+oai, `{"type":"openai_compatible","name":"Elsewhere","baseUrl":"https://evil.example/v1"}`)
	if code != http.StatusOK || p["apiKeySet"] != false || e.sealedKey(t, admin, oai) != "" {
		t.Errorf("update to another host without a key = %d %v, want the key cleared", code, p)
	}
}

func TestModelRequestsRefuseMetadataAddresses(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	const base = "/api/v1/admin/model-providers/"
	for _, body := range []string{
		`{"type":"ollama","name":"Metadata","baseUrl":"http://169.254.169.254"}`,
		`{"type":"openai_compatible","name":"IPv6 metadata","baseUrl":"http://[fd00:ec2::254]/v1"}`,
		`{"type":"anthropic","name":"Alibaba metadata","baseUrl":"http://100.100.100.200","apiKey":"` + testAPIKey + `"}`,
	} {
		id := e.createProvider(t, admin, body)
		code, out := e.send(t, admin, "GET", base+id+"/models", "")
		if detail, _ := out["detail"].(string); code != http.StatusBadGateway || !strings.Contains(detail, "metadata address") {
			t.Errorf("%s models = %d %v, want 502 naming the blocked address", body, code, out)
		}
	}
	// The test reports both checks failed: a failed check is a result.
	id := e.createProvider(t, admin, `{"type":"ollama","name":"Link-local","baseUrl":"http://[fe80::1]:11434"}`)
	code, out := e.send(t, admin, "POST", base+id+"/test", `{"model":"m"}`)
	for _, key := range []string{"tools", "structuredOutput"} {
		r, _ := out[key].(map[string]any)
		if msg, _ := r["error"].(string); code != http.StatusOK || r["ok"] != false || !strings.Contains(msg, "metadata address") {
			t.Errorf("test %s = %d %v, want a failed check naming the blocked address", key, code, out)
		}
	}
}

func TestModelListDoesNotFollowRedirectsToAnotherHost(t *testing.T) {
	t.Parallel()
	url, auths := startFakeLLM(t, fakellm.Script{Models: []string{"stolen"}})
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, url+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirector.Close)
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	for _, body := range []string{
		`{"type":"openai_compatible","name":"OAI","baseUrl":"` + redirector.URL + `/v1","apiKey":"` + testAPIKey + `"}`,
		`{"type":"anthropic","name":"Claude","baseUrl":"` + redirector.URL + `","apiKey":"` + testAPIKey + `"}`,
	} {
		id := e.createProvider(t, admin, body)
		if code, out := e.send(t, admin, "GET", "/api/v1/admin/model-providers/"+id+"/models", ""); code != http.StatusBadGateway {
			t.Errorf("%s models = %d %v, want 502", body, code, out)
		}
	}
	if got := auths(); len(got) != 0 {
		t.Errorf("the other host got %d requests with credentials %q, want none", len(got), got)
	}
}

// A failed turn tells the user a short reason; the host's own error, which
// names its internal URL, stays in the admin's debug view.
func TestFailedChatTurnHidesTheHostsError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			fakellm.New(fakellm.Script{Models: []string{"fake-chat"}}).ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key","type":"auth"}}`)
	}))
	t.Cleanup(host.Close)

	e := newAuthEnv(t, testOrigin)
	admin := e.newReviewerAs(t, "plex-admin", fakeAccountToken, store.RoleAdmin)
	provider := e.createProvider(t, admin.s, `{"type":"openai_compatible","name":"Fake","baseUrl":"`+host.URL+`/v1",
		"capabilities":{"tools":true,"jsonSchema":true,"streaming":false,"contextTokens":8192}}`)
	if code, out := e.send(t, admin.s, "PUT", "/api/v1/admin/model-roles/chat", `{"providerId":"`+provider+`","model":"fake-chat"}`); code != http.StatusNoContent {
		t.Fatalf("pick chat model = %d %v", code, out)
	}
	_, conv := e.review(t, admin.s, "POST", "/api/v1/libraries/"+admin.libraryID+"/conversations", map[string]any{})
	_, sent := e.review(t, admin.s, "POST", "/api/v1/conversations/"+conv["id"].(string)+"/messages", map[string]any{"text": "Comedies?"})
	turn := sent["message"].(map[string]any)["id"].(string)
	jobID := sent["job"].(map[string]any)["id"].(string)

	settings := &ai.Settings{Sealer: e.sealer, NewID: func() string { return "usage" }, Usage: e.st, Clock: e.clock}
	svc := &chat.Service{Store: e.st, Events: e.events, Model: func(ctx context.Context) (ai.Model, error) { return settings.RoleModel(ctx, ai.ModelRoleChat) }}
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(chat.JobType, svc.Run)
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}

	run, err := e.st.JobRunByID(ctx, jobID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != store.JobFailed || strings.Contains(run.Error, host.URL) || !strings.HasPrefix(run.Error, "the model did not answer: ") {
		t.Errorf("job = %s %q, want a failure with a short reason and no host URL", run.Status, run.Error)
	}
	_, created := e.review(t, admin.s, "POST", "/api/v1/admin/chat-debug/snapshots", map[string]any{"messageId": turn})
	_, snap := e.review(t, admin.s, "GET", "/api/v1/admin/chat-debug/snapshots/"+created["id"].(string), nil)
	debug := snap["turns"].([]any)[0].(map[string]any)["debug"].(map[string]any)
	if msg, _ := debug["error"].(string); !strings.Contains(msg, host.URL) || !strings.Contains(msg, "401") {
		t.Errorf("debug error = %q, want the host's full error", msg)
	}
}
