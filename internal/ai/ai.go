// Package ai is Mithrandir's own interface to language models: chat with
// tools and optional structured output, and embeddings. Providers are
// implemented with Genkit inside this package; no other package imports
// Genkit.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Role is who wrote a message.
type Role string

// The roles a message can have.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is one turn of a conversation. An assistant message carries text
// or tool calls; a tool message carries the results of those calls.
type Message struct {
	Role        Role         `json:"role"`
	Text        string       `json:"text,omitempty"`
	ToolCalls   []ToolCall   `json:"toolCalls,omitempty"`
	ToolResults []ToolResult `json:"toolResults,omitempty"`
}

// ToolCall is a call the model asked for.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
	// Signature is opaque state the host attached to the call, such as
	// Gemini's thought signature, which must go back with it.
	Signature []byte `json:"signature,omitempty"`
}

// ToolResult answers a ToolCall. A failed tool answers with
// {"error": "..."} so the model can read what went wrong.
type ToolResult struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Output json.RawMessage `json:"output"`
}

// Capabilities says what a model can do. The caller states them when it
// configures a model (from a preset or the provider's Test button); the
// provider does not guess.
type Capabilities struct {
	Tools bool
	// JSONSchema means the host enforces a JSON schema on the reply. Without
	// it, structured output is asked for in the prompt and parsed.
	JSONSchema bool
	Streaming  bool
	// ContextTokens is the model's context window, or zero if unknown.
	ContextTokens int
	// ParallelCalls is how many calls at once a job may send the model's
	// host (see ParallelCalls); zero or one means one at a time.
	ParallelCalls int
}

// Request is one chat call.
type Request struct {
	System   string
	Messages []Message
	// Tools the model may call. The tool loop runs inside Chat, at most
	// MaxToolTurns rounds (zero means DefaultMaxToolTurns).
	Tools        []Tool
	MaxToolTurns int
	// ReturnToolCalls hands the model's tool calls back unrun, for a caller
	// that runs its own tool loop: Response.Messages is then the one
	// assistant message that asked for them, and Tools only tell the model
	// what it may call.
	ReturnToolCalls bool
	// NoThinking asks a model that thinks before it answers to answer at
	// once, for a small job whose thinking costs far more time than it is
	// worth. Only Ollama takes it, and a model that cannot stop thinking
	// ignores it; elsewhere the model keeps its default.
	NoThinking bool
	// OnText, when set, receives the reply text as it streams. Models
	// without streaming call it once with the whole reply.
	OnText func(chunk string) error
	// Output, when set, is a pointer to a Go value; the reply must be JSON
	// matching its type and is decoded into it. Use Structured instead of
	// setting it directly. It cannot be combined with Tools (see docs/architecture.md:
	// small local models fail tool calls under a schema constraint).
	Output any
}

// DefaultMaxToolTurns bounds the tool loop when a request does not.
const DefaultMaxToolTurns = 5

// Usage is the token count of one call, summed over its tool rounds.
// InputTokens counts every input token, including those read from or
// written to the host's prompt cache, which CacheReadTokens and
// CacheWriteTokens count again apart because they are priced apart.
type Usage struct {
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
}

// Response is the outcome of a chat call.
type Response struct {
	// Text is the final assistant reply.
	Text string
	// Messages are the turns the call added after the request's messages:
	// tool calls, tool results and the final reply.
	Messages []Message
	Usage    Usage
}

// Model is a chat model.
type Model interface {
	Capabilities() Capabilities
	Chat(ctx context.Context, req Request) (*Response, error)
}

// Embedder turns texts into vectors, one per text, in order.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// ErrInvalidOutput wraps the error of a structured call whose reply is not
// JSON matching the requested type. The call reached the model, so retrying
// it with the error in the prompt can help, unlike a transport failure.
var ErrInvalidOutput = errors.New("ai: the reply does not match the output schema")

// ErrToolsWithSchema is returned for a request that sets both Tools and
// Output.
var ErrToolsWithSchema = errors.New("ai: a request cannot combine tools and structured output")

// Structured runs req and decodes the reply into a T, whose JSON schema is
// sent to the model.
func Structured[T any](ctx context.Context, m Model, req Request) (T, *Response, error) {
	var out T
	req.Output = &out
	resp, err := m.Chat(ctx, req)
	if err != nil {
		return out, nil, err
	}
	return out, resp, nil
}

// Tool is a function the model may call. Make one with NewTool.
type Tool struct {
	Name        string
	Description string
	// input is a zero value of the tool's input type; providers generate
	// the input schema from it.
	input any
	run   func(ctx context.Context, input json.RawMessage) (any, error)
}

// NewTool defines a tool whose input is decoded into an In. The input
// schema is generated from In, so it is written once, in Go.
func NewTool[In any](name, description string, fn func(ctx context.Context, in In) (any, error)) Tool {
	var zero In
	return Tool{
		Name:        name,
		Description: description,
		input:       zero,
		run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var in In
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, fmt.Errorf("invalid input for %s: %w", name, err)
			}
			return fn(ctx, in)
		},
	}
}

// NewRawTool defines a tool that reads its input as raw JSON, for a caller
// that decodes and checks the input itself. input is a zero value of the
// input type; the input schema is generated from it.
func NewRawTool(name, description string, input any, fn func(ctx context.Context, input json.RawMessage) (any, error)) Tool {
	return Tool{Name: name, Description: description, input: input, run: fn}
}

// call runs the tool and never fails: an error, including a panic or bad
// input, becomes an {"error": ...} result for the model to read.
func (t Tool) call(ctx context.Context, raw json.RawMessage) (out any) {
	defer func() {
		if r := recover(); r != nil {
			out = toolError(fmt.Errorf("tool %s panicked: %v", t.Name, r))
		}
	}()
	res, err := t.run(ctx, raw)
	if err != nil {
		return toolError(err)
	}
	return res
}

func toolError(err error) map[string]string { return map[string]string{"error": err.Error()} }
