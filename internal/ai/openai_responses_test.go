package ai

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	gai "github.com/firebase/genkit/go/ai"
	"github.com/openai/openai-go/responses"
)

func TestUsesResponsesAPI(t *testing.T) {
	for url, want := range map[string]bool{
		"https://api.openai.com/v1":      true,
		"https://API.openai.com/v1/":     true,
		"https://openrouter.ai/api/v1":   false,
		"http://localhost:8080/v1":       false,
		"https://api.openai.com.evil/v1": false,
		"::not a url":                    false,
	} {
		if got := usesResponsesAPI(url); got != want {
			t.Errorf("usesResponsesAPI(%q) = %v, want %v", url, got, want)
		}
	}
}

func TestResponsesParams(t *testing.T) {
	req := &gai.ModelRequest{
		Messages: []*gai.Message{
			gai.NewSystemTextMessage("Be brief."),
			gai.NewSystemTextMessage("Use tools."),
			gai.NewUserTextMessage("Who directed The General?"),
			gai.NewModelMessage(gai.NewTextPart("Let me look."), gai.NewToolRequestPart(&gai.ToolRequest{Ref: "call_1", Name: "lookup", Input: map[string]any{"title": "The General"}})),
			gai.NewMessage(gai.RoleTool, nil, gai.NewToolResponsePart(&gai.ToolResponse{Ref: "call_1", Name: "lookup", Output: map[string]any{"director": "Buster Keaton"}})),
		},
		Tools:      []*gai.ToolDefinition{nil, {Name: "lookup", Description: "Look up a film.", InputSchema: map[string]any{"type": "object"}}},
		ToolChoice: gai.ToolChoiceRequired,
	}
	params, err := responsesParams("gpt-6.3-astra", req)
	if err != nil {
		t.Fatalf("responsesParams: %v", err)
	}
	b, err := params.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"instructions":"Be brief.\n\nUse tools."`,
		`{"content":"Let me look.","role":"assistant"}`,
		`{"arguments":"{\"title\":\"The General\"}","call_id":"call_1","name":"lookup","type":"function_call"}`,
		`{"call_id":"call_1","output":"{\"director\":\"Buster Keaton\"}","type":"function_call_output"}`,
		`"tool_choice":"required"`,
		`"store":false`,
	} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("request %s\nwants %s", b, want)
		}
	}
	if bytes.Contains(b, []byte("reasoning")) {
		t.Errorf("request %s sets reasoning; the model's default should stand", b)
	}
}

func TestResponsesParamsRejects(t *testing.T) {
	for name, req := range map[string]*gai.ModelRequest{
		"no messages":        {},
		"only a system":      {Messages: []*gai.Message{gai.NewSystemTextMessage("hi")}},
		"an unknown role":    {Messages: []*gai.Message{gai.NewMessage("narrator", nil, gai.NewTextPart("hi"))}},
		"a bad tool choice":  {Messages: []*gai.Message{gai.NewUserTextMessage("hi")}, ToolChoice: "sometimes"},
		"unencodable input":  {Messages: []*gai.Message{gai.NewModelMessage(gai.NewToolRequestPart(&gai.ToolRequest{Name: "x", Input: make(chan int)}))}},
		"unencodable output": {Messages: []*gai.Message{gai.NewMessage(gai.RoleTool, nil, gai.NewToolResponsePart(&gai.ToolResponse{Name: "x", Output: make(chan int)}))}},
	} {
		if _, err := responsesParams("m", req); err == nil {
			t.Errorf("%s: responsesParams succeeded", name)
		}
	}
}

func TestFromResponse(t *testing.T) {
	decode := func(t *testing.T, s string) *responses.Response {
		t.Helper()
		var r responses.Response
		if err := r.UnmarshalJSON([]byte(s)); err != nil {
			t.Fatal(err)
		}
		return &r
	}
	t.Run("failed", func(t *testing.T) {
		_, err := fromResponse(decode(t, `{"status":"failed","error":{"code":"server_error","message":"boom"},"output":[]}`))
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("err = %v, want the response's error", err)
		}
	})
	t.Run("bad arguments", func(t *testing.T) {
		_, err := fromResponse(decode(t, `{"status":"completed","output":[{"type":"function_call","call_id":"c","name":"x","arguments":"{"}]}`))
		if err == nil {
			t.Error("fromResponse accepted arguments that are not JSON")
		}
	})
	for _, tt := range []struct {
		name, body string
		reason     gai.FinishReason
		message    string
	}{
		{"refusal", `{"status":"completed","output":[{"type":"message","content":[{"type":"refusal","refusal":"no"}]}]}`, gai.FinishReasonBlocked, "no"},
		{"out of tokens", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[]}`, gai.FinishReasonLength, "max_output_tokens"},
		{"filtered", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[]}`, gai.FinishReasonBlocked, "content_filter"},
		{"incomplete otherwise", `{"status":"incomplete","incomplete_details":{"reason":"other"},"output":[]}`, gai.FinishReasonOther, "other"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := fromResponse(decode(t, tt.body))
			if err != nil {
				t.Fatal(err)
			}
			if resp.FinishReason != tt.reason || resp.FinishMessage != tt.message {
				t.Errorf("finish = %s %q, want %s %q", resp.FinishReason, resp.FinishMessage, tt.reason, tt.message)
			}
		})
	}
}

func TestResponsesUsage(t *testing.T) {
	var u responses.ResponseUsage
	if err := u.UnmarshalJSON([]byte(`{"input_tokens":100,"input_tokens_details":{"cached_tokens":40},"output_tokens":30,"output_tokens_details":{"reasoning_tokens":20},"total_tokens":130}`)); err != nil {
		t.Fatal(err)
	}
	got := responsesUsage(u)
	if got.InputTokens != 100 || got.OutputTokens != 10 || got.ThoughtsTokens != 20 || got.CachedContentTokens != 40 || got.TotalTokens != 130 {
		t.Errorf("usage = %+v, want reasoning apart from the 10 reply tokens", got)
	}
}

// sseTransport answers every request with one server-sent event stream.
type sseTransport struct{ events []string }

func (s sseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var b strings.Builder
	for _, e := range s.events {
		b.WriteString("data: " + e + "\n\n")
	}
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(b.String())), Request: req,
	}, nil
}

func TestResponsesStreamFailures(t *testing.T) {
	for name, tt := range map[string]struct {
		events []string
		want   string
	}{
		"error event":    {[]string{`{"type":"error","code":"server_error","message":"overloaded"}`}, "overloaded"},
		"failed":         {[]string{`{"type":"response.failed","response":{"status":"failed","error":{"code":"server_error","message":"broke"},"output":[]}}`}, "broke"},
		"cut off":        {[]string{`{"type":"response.output_text.delta","delta":"Hel"}`}, "before the response finished"},
		"callback error": {[]string{`{"type":"response.output_text.delta","delta":"Hel"}`}, "stop"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := NewOpenAICompatible(context.Background(), OpenAICompatibleConfig{
				Name: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "k",
				HTTPClient: &http.Client{Transport: sseTransport{tt.events}},
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.Model("gpt-6.3-astra", Capabilities{Streaming: true}).Chat(context.Background(), Request{
				Messages: []Message{{Role: RoleUser, Text: "hi"}},
				OnText: func(string) error {
					if name == "callback error" {
						return errStop
					}
					return nil
				},
			})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to say %q", err, tt.want)
			}
		})
	}
}

type stopError struct{}

func (stopError) Error() string { return "stop" }

var errStop = stopError{}
