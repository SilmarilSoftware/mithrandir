package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestModelUsageRecordsProviderTests(t *testing.T) {
	t.Parallel()
	steps := []fakellm.Step{toolCall("add", `{"a":2,"b":3}`), textReply("It is 5."), textReply(`{"sum":5}`)}
	url, _ := startFakeLLM(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: steps})
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	id := e.createProvider(t, admin, `{"type":"openai_compatible","name":"Fake","baseUrl":"`+url+`/v1","monthlyTokenCap":100000,
		"capabilities":{"tools":true,"jsonSchema":true,"streaming":false,"contextTokens":0}}`)
	idle := e.createProvider(t, admin, `{"type":"ollama","name":"Idle","baseUrl":"http://ollama.invalid:11434"}`)

	if code, out := e.send(t, admin, "POST", "/api/v1/admin/model-providers/"+id+"/test", `{"model":"fake-chat"}`); code != http.StatusOK {
		t.Fatalf("test = %d %v", code, out)
	}
	code, out := e.send(t, admin, "GET", "/api/v1/admin/model-usage", "")
	if code != http.StatusOK {
		t.Fatalf("usage = %d %v", code, out)
	}
	// The env's clock is in November 2026, so the default period is that month.
	if out["since"] != "2026-11-01T00:00:00Z" || out["until"] != "2026-12-01T00:00:00Z" {
		t.Errorf("default period = %v to %v, want the current month in UTC", out["since"], out["until"])
	}
	ps := out["providers"].([]any)
	if len(ps) != 2 {
		t.Fatalf("providers = %v, want both", ps)
	}
	fake, other := ps[0].(map[string]any), ps[1].(map[string]any)
	// The test makes two calls: the tool call (with its tool round) and the
	// schema call. fakellm reports one token in and one out per reply.
	if fake["providerId"] != id || fake["providerName"] != "Fake" || fake["calls"] != 2.0 || fake["failedCalls"] != 0.0 ||
		fake["inputTokens"].(float64) < 2 || fake["outputTokens"].(float64) < 2 || fake["monthlyTokenCap"] != 100000.0 {
		t.Errorf("Fake usage = %v", fake)
	}
	if other["providerId"] != idle || other["calls"] != 0.0 || other["inputTokens"] != 0.0 {
		t.Errorf("Idle usage = %v, want zeros", other)
	}

	// A period before the calls holds none of them.
	code, out = e.send(t, admin, "GET", "/api/v1/admin/model-usage?since=2026-10-01T00:00:00Z&until=2026-11-01T00:00:00Z", "")
	if code != http.StatusOK || out["providers"].([]any)[0].(map[string]any)["calls"] != 0.0 {
		t.Errorf("October usage = %d %v, want no calls", code, out)
	}
	for _, q := range []string{"?since=2026-11-01T00:00:00Z", "?since=2026-12-01T00:00:00Z&until=2026-11-01T00:00:00Z", "?since=yesterday&until=2026-11-01T00:00:00Z"} {
		if code, out := e.send(t, admin, "GET", "/api/v1/admin/model-usage"+q, ""); code != http.StatusUnprocessableEntity {
			t.Errorf("usage %s = %d %v, want 422", q, code, out)
		}
	}

	member := e.signIn(t, "plex-member", store.RoleMember)
	if code, out := e.send(t, member, "GET", "/api/v1/admin/model-usage", ""); code != http.StatusNotFound {
		t.Errorf("member usage = %d %v, want 404", code, out)
	}
}

func TestModelTokenCapRefusesCalls(t *testing.T) {
	t.Parallel()
	// No steps: the fake fails the test if any request reaches it.
	url, _ := startFakeLLM(t, fakellm.Script{Models: []string{"fake-chat"}})
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	const base = "/api/v1/admin/model-providers"
	body := `{"type":"openai_compatible","name":"Capped","baseUrl":"` + url + `/v1","monthlyTokenCap":%d}`
	if code, out := e.send(t, admin, "POST", base, strings.Replace(body, "%d", "-1", 1)); code != http.StatusUnprocessableEntity {
		t.Errorf("create with a negative cap = %d %v, want 422", code, out)
	}
	id := e.createProvider(t, admin, strings.Replace(body, "%d", "500", 1))
	code, p := e.send(t, admin, "GET", base, "")
	if got := p["providers"].([]any)[0].(map[string]any)["monthlyTokenCap"]; code != http.StatusOK || got != 500.0 {
		t.Fatalf("listed cap = %v, want 500", got)
	}

	ctx := context.Background()
	if err := e.st.RecordAIUsage(ctx, store.AIUsage{ProviderID: id, Role: "chat", Model: "fake-chat", InputTokens: 400, OutputTokens: 100, Latency: time.Second, OK: true}); err != nil {
		t.Fatal(err)
	}
	code, out := e.send(t, admin, "POST", base+"/"+id+"/test", `{"model":"fake-chat"}`)
	if code != http.StatusOK {
		t.Fatalf("test = %d %v", code, out)
	}
	for _, key := range []string{"tools", "structuredOutput"} {
		r := out[key].(map[string]any)
		if msg, _ := r["error"].(string); r["ok"] != false || !strings.Contains(msg, "monthly token cap") || !strings.Contains(msg, "500") {
			t.Errorf("%s = %v, want a failure naming the cap", key, r)
		}
	}

	// An update that leaves the cap out keeps it; zero removes it.
	keep := `{"type":"openai_compatible","name":"Renamed","baseUrl":"` + url + `/v1"}`
	if code, out := e.send(t, admin, "PUT", base+"/"+id, keep); code != http.StatusOK || out["monthlyTokenCap"] != 500.0 {
		t.Errorf("update without a cap = %d %v, want the cap kept", code, out)
	}
	if code, out := e.send(t, admin, "PUT", base+"/"+id, strings.Replace(body, "%d", "0", 1)); code != http.StatusOK || out["monthlyTokenCap"] != 0.0 {
		t.Errorf("remove cap = %d %v", code, out)
	}
}
