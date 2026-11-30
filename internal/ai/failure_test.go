package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestExplain(t *testing.T) {
	t.Parallel()
	anthropic := store.AIProvider{Name: "Anthropic", Type: TypeAnthropic, MonthlyTokenCap: 500}
	ollama := store.AIProvider{Name: "Home Ollama", Type: TypeOllama, BaseURL: "http://ollama.lan:11434"}
	for _, tc := range []struct {
		name string
		err  error
		p    store.AIProvider
		kind FailureKind
		want string
	}{
		{"401", fmt.Errorf("%w: %w", ErrHost, &StatusError{Code: 401}), anthropic, FailureAuth,
			"Anthropic rejected the API key. Check it in the provider."},
		{"403", fmt.Errorf("ai: generate: %w", &StatusError{Code: 403}), anthropic, FailureAuth,
			"Anthropic rejected the API key. Check it in the provider."},
		{"timeout", fmt.Errorf("ai: generate: %w", context.DeadlineExceeded), ollama, FailureUnreachable,
			"Couldn't reach ollama.lan:11434."},
		{"dns", fmt.Errorf("model host dial: %w", &net.DNSError{Err: "no such host", Name: "ollama.lan", IsNotFound: true}), ollama, FailureUnreachable,
			"Couldn't reach ollama.lan:11434."},
		{"refused", &net.OpError{Op: "dial", Err: errors.New("connection refused")}, anthropic, FailureUnreachable,
			"Couldn't reach api.anthropic.com."},
		{"blocked address", fmt.Errorf("model host dial: %w", ErrBlockedAddress), ollama, FailureUnreachable,
			"ollama.lan:11434 is a link-local or cloud metadata address, which can't be a model host."},
		{"unknown model", errors.New(`failed to query capabilities: server returned non-200 status: 404, body: {"error":"model \"claude-x\" not found"}`), ollama, FailureModel,
			"Home Ollama doesn't have a model called claude-x."},
		{"token cap", fmt.Errorf("%w: Anthropic used 500 of its 500 tokens this month", ErrTokenCap), anthropic, FailureCap,
			"Anthropic reached its monthly token cap of 500 tokens. Raise it in the provider."},
		{"invalid output", fmt.Errorf("%w: not JSON", ErrInvalidOutput), anthropic, FailureUnsupported,
			"claude-x answered, but its reply didn't match the JSON schema."},
		{"server error", &StatusError{Code: 500}, anthropic, FailureOther,
			"The call to Anthropic failed. The server log has the details."},
		{"other", errors.New("something odd"), anthropic, FailureOther,
			"The call to Anthropic failed. The server log has the details."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Explain(tc.err, tc.p, "claude-x")
			if got.Kind != tc.kind || got.Message != tc.want {
				t.Errorf("Explain = %+v, want %s %q", got, tc.kind, tc.want)
			}
		})
	}
}

func TestExplainList(t *testing.T) {
	t.Parallel()
	p := store.AIProvider{Name: "Anthropic", Type: TypeAnthropic}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&StatusError{Code: 401}, "Couldn't load Anthropic's model list (the key was rejected)."},
		{context.DeadlineExceeded, "Couldn't load Anthropic's model list (couldn't reach api.anthropic.com)."},
		{ErrBlockedAddress, "Couldn't load Anthropic's model list (its address is a link-local or cloud metadata address)."},
		{&StatusError{Code: 404}, "Couldn't load Anthropic's model list."},
	} {
		if got := ExplainList(tc.err, p).Message; got != tc.want {
			t.Errorf("ExplainList(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

// Each provider type's client reports a rejected key and an unknown model in
// its own way; Classify sees through all of them.
func TestClassifyRealClientErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, code := range []int{http.StatusUnauthorized, http.StatusNotFound} {
		host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"x","message":"no"},"request_id":"req_1"}`)
		}))
		t.Cleanup(host.Close)
		want := map[int]FailureKind{http.StatusUnauthorized: FailureAuth, http.StatusNotFound: FailureModel}[code]
		hosts := map[string]func() (Host, error){
			"anthropic": func() (Host, error) {
				return NewAnthropic(ctx, AnthropicConfig{APIKey: "k", BaseURL: host.URL, HTTPClient: host.Client()})
			},
			"openai compatible": func() (Host, error) {
				return NewOpenAICompatible(ctx, OpenAICompatibleConfig{Name: "oai", BaseURL: host.URL + "/v1", APIKey: "k", HTTPClient: host.Client()})
			},
			"ollama": func() (Host, error) {
				return NewOllama(ctx, OllamaConfig{BaseURL: host.URL, HTTPClient: host.Client()})
			},
		}
		for name, connect := range hosts {
			h, err := connect()
			if err != nil {
				t.Fatalf("%s: connect = %v", name, err)
			}
			res := TestModel(ctx, h.Model("m", Capabilities{Tools: true}))
			for check, r := range map[string]CheckResult{"tools": res.Tools, "structured": res.Structured} {
				if r.OK || r.Err == nil {
					t.Fatalf("%s %d %s = %+v, want a failed call", name, code, check, r)
				}
				if got := Classify(r.Err); got != want {
					t.Errorf("%s %d %s: Classify(%v) = %s, want %s", name, code, check, r.Err, got, want)
				}
				if strings.Contains(Explain(r.Err, store.AIProvider{Name: name}, "m").Message, "req_1") {
					t.Errorf("%s %d %s: the explanation carries the raw body", name, code, check)
				}
			}
		}
	}
}
