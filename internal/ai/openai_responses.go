package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	gai "github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/core/api"
	"github.com/openai/openai-go"
	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/responses"
)

// OpenAI's newer reasoning models (the GPT-6 Astra family among them) reason
// by default and refuse function tools on /v1/chat/completions, and some of
// them refuse reasoning_effort "none" as well, so the only way to give them
// tools is the Responses API. Requests to OpenAI's own API therefore go to
// /v1/responses; every other OpenAI-compatible host (OpenRouter, llama.cpp,
// LM Studio, vLLM) keeps chat completions, which is what they serve.
//
// The request leaves reasoning effort to the model's default, so a reasoning
// model keeps reasoning while it calls tools. It is stateless: store is false
// and the whole conversation goes with every request, as with chat
// completions. Reasoning items are not sent back between tool rounds; the
// calls and their results carry the conversation, as they do on chat
// completions.

// openAIHost is the host of OpenAI's own API.
const openAIHost = "api.openai.com"

// usesResponsesAPI reports whether baseURL is OpenAI's own API, whose chat
// models are served through the Responses API.
func usesResponsesAPI(baseURL string) bool {
	u, err := url.Parse(baseURL)
	return err == nil && strings.EqualFold(u.Hostname(), openAIHost)
}

// newResponsesModel returns an unregistered Genkit model named
// provider/name that answers through client's Responses API.
func newResponsesModel(client *openai.Client, provider, name string, caps Capabilities) *gai.ModelAction {
	opts := &gai.ModelOptions{Label: provider + " " + name, Supports: modelSupports(caps)}
	return gai.NewModelAction(api.NewName(provider, name), opts, func(
		ctx context.Context, req *gai.ModelRequest, _ any, cb gai.ModelStreamCallback,
	) (*gai.ModelResponse, error) {
		params, err := responsesParams(name, req)
		if err != nil {
			return nil, err
		}
		if cb == nil {
			r, err := client.Responses.New(ctx, params)
			if err != nil {
				return nil, fmt.Errorf("failed to create response: %w", err)
			}
			return fromResponse(r)
		}
		return streamResponse(ctx, client, params, cb)
	})
}

// streamResponse sends params as a stream, hands each piece of reply text
// to cb, and returns the finished response.
func streamResponse(ctx context.Context, client *openai.Client, params responses.ResponseNewParams, cb gai.ModelStreamCallback) (*gai.ModelResponse, error) {
	stream := client.Responses.NewStreaming(ctx, params)
	defer func() { _ = stream.Close() }()
	for stream.Next() {
		ev := stream.Current()
		switch ev.Type {
		case "response.output_text.delta":
			if ev.Delta.OfString == "" {
				continue
			}
			chunk := &gai.ModelResponseChunk{Role: gai.RoleModel, Content: []*gai.Part{gai.NewTextPart(ev.Delta.OfString)}}
			if err := cb(ctx, chunk); err != nil {
				return nil, err
			}
		case "response.completed", "response.incomplete", "response.failed":
			r := ev.Response
			return fromResponse(&r)
		case "error":
			return nil, fmt.Errorf("failed to create response: %s (%s)", ev.Message, ev.Code)
		}
	}
	if err := stream.Err(); err != nil {
		return nil, fmt.Errorf("failed to create response: %w", err)
	}
	return nil, errors.New("failed to create response: the stream ended before the response finished")
}

// responsesParams turns a Genkit request into a Responses API request.
func responsesParams(model string, req *gai.ModelRequest) (responses.ResponseNewParams, error) {
	params := responses.ResponseNewParams{
		Model: model,
		Store: openai.Bool(false),
	}
	var system []string
	var input responses.ResponseInputParam
	for _, m := range req.Messages {
		if m.Role == gai.RoleSystem {
			system = append(system, m.Text())
			continue
		}
		items, err := responsesItems(m)
		if err != nil {
			return params, err
		}
		input = append(input, items...)
	}
	if len(input) == 0 {
		return params, errors.New("no messages provided")
	}
	params.Input = responses.ResponseNewParamsInputUnion{OfInputItemList: input}
	if len(system) > 0 {
		params.Instructions = openai.String(strings.Join(system, "\n\n"))
	}
	for _, t := range req.Tools {
		if t == nil || t.Name == "" {
			continue
		}
		params.Tools = append(params.Tools, responses.ToolUnionParam{OfFunction: &responses.FunctionToolParam{
			Name:        t.Name,
			Description: openai.String(t.Description),
			Parameters:  t.InputSchema,
			Strict:      openai.Bool(false),
		}})
	}
	switch req.ToolChoice {
	case "":
	case gai.ToolChoiceAuto, gai.ToolChoiceNone, gai.ToolChoiceRequired:
		params.ToolChoice.OfToolChoiceMode = param.NewOpt(responses.ToolChoiceOptions(req.ToolChoice))
	default:
		return params, fmt.Errorf("unsupported tool choice %q", req.ToolChoice)
	}
	// As on chat completions, a constrained JSON request sends its schema
	// strictly; any other format rides on the instructions Genkit adds to
	// the prompt.
	if o := req.Output; o != nil && o.Constrained && o.Schema != nil && o.Format == gai.OutputFormatJSON {
		params.Text.Format = responses.ResponseFormatTextConfigUnionParam{OfJSONSchema: &responses.ResponseFormatTextJSONSchemaConfigParam{
			Name:   "output",
			Schema: o.Schema,
			Strict: openai.Bool(true),
		}}
	}
	return params, nil
}

// responsesItems turns one user, model or tool message into input items.
func responsesItems(m *gai.Message) ([]responses.ResponseInputItemUnionParam, error) {
	var items []responses.ResponseInputItemUnionParam
	switch m.Role {
	case gai.RoleUser:
		items = append(items, responses.ResponseInputItemParamOfMessage(m.Text(), responses.EasyInputMessageRoleUser))
	case gai.RoleModel:
		if t := m.Text(); t != "" {
			items = append(items, responses.ResponseInputItemParamOfMessage(t, responses.EasyInputMessageRoleAssistant))
		}
		for _, p := range m.Content {
			if !p.IsToolRequest() {
				continue
			}
			args, err := json.Marshal(p.ToolRequest.Input)
			if err != nil {
				return nil, fmt.Errorf("tool call %s input: %w", p.ToolRequest.Name, err)
			}
			items = append(items, responses.ResponseInputItemParamOfFunctionCall(string(args), p.ToolRequest.Ref, p.ToolRequest.Name))
		}
	case gai.RoleTool:
		for _, p := range m.Content {
			if !p.IsToolResponse() {
				continue
			}
			out, err := json.Marshal(p.ToolResponse.Output)
			if err != nil {
				return nil, fmt.Errorf("tool result %s output: %w", p.ToolResponse.Name, err)
			}
			items = append(items, responses.ResponseInputItemParamOfFunctionCallOutput(p.ToolResponse.Ref, string(out)))
		}
	default:
		return nil, fmt.Errorf("unknown message role %q", m.Role)
	}
	return items, nil
}

// fromResponse turns a finished Responses API response into Genkit's form.
func fromResponse(r *responses.Response) (*gai.ModelResponse, error) {
	if r.Status == "failed" {
		return nil, fmt.Errorf("failed to create response: %s (%s)", r.Error.Message, r.Error.Code)
	}
	msg := &gai.Message{Role: gai.RoleModel}
	resp := &gai.ModelResponse{Message: msg, Usage: responsesUsage(r.Usage), FinishReason: gai.FinishReasonStop}
	for _, item := range r.Output {
		switch item.Type {
		case "message":
			for _, c := range item.Content {
				switch c.Type {
				case "output_text":
					msg.Content = append(msg.Content, gai.NewTextPart(c.Text))
				case "refusal":
					resp.FinishReason, resp.FinishMessage = gai.FinishReasonBlocked, c.Refusal
				}
			}
		case "function_call":
			var in any
			if item.Arguments != "" {
				if err := json.Unmarshal([]byte(item.Arguments), &in); err != nil {
					return nil, fmt.Errorf("could not parse tool args: %w", err)
				}
			}
			msg.Content = append(msg.Content, gai.NewToolRequestPart(&gai.ToolRequest{Ref: item.CallID, Name: item.Name, Input: in}))
		}
	}
	if r.Status == "incomplete" {
		resp.FinishMessage = r.IncompleteDetails.Reason
		resp.FinishReason = gai.FinishReasonOther
		switch r.IncompleteDetails.Reason {
		case "max_output_tokens":
			resp.FinishReason = gai.FinishReasonLength
		case "content_filter":
			resp.FinishReason = gai.FinishReasonBlocked
		}
	}
	return resp, nil
}

// responsesUsage maps the Responses API's usage onto Genkit's convention:
// output excludes the reasoning, which is reported beside it.
func responsesUsage(u responses.ResponseUsage) *gai.GenerationUsage {
	reasoning := int(u.OutputTokensDetails.ReasoningTokens)
	output := int(u.OutputTokens)
	if output >= reasoning {
		output -= reasoning
	}
	return &gai.GenerationUsage{
		InputTokens:         int(u.InputTokens),
		OutputTokens:        output,
		ThoughtsTokens:      reasoning,
		TotalTokens:         int(u.TotalTokens),
		CachedContentTokens: int(u.InputTokensDetails.CachedTokens),
	}
}
