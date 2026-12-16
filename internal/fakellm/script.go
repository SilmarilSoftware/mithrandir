package fakellm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// Script is what a Fake answers: the models it lists and, in order, one step
// per chat completion request.
type Script struct {
	// Unordered makes each chat request take the first unused step it
	// matches instead of the next step; a request no step matches gets the
	// fallback. Demo mode uses it, since its background jobs and the
	// person's chats ask in no fixed order.
	Unordered bool `json:"unordered,omitempty"`
	// Repeat, on an unordered script, answers a request the same way
	// however often it was asked before: among the steps it matches, the
	// ones that name it most closely (the longest LastUserContains) count,
	// and it takes the one its turn has reached, the first when no
	// assistant message follows its last user message, the second after
	// one, and so on. Past the last it gets the fallback. Demo mode uses it,
	// so every visitor gets the same answers.
	Repeat bool     `json:"repeat,omitempty"`
	Models []string `json:"models"`
	// EmbeddingDimensions is the length of each embedding vector. Zero means 8.
	EmbeddingDimensions int    `json:"embeddingDimensions,omitempty"`
	Steps               []Step `json:"steps"`
	// Fallback, when set, answers every chat request after the steps are
	// used up, whatever it asks. Demo mode uses it so background jobs end
	// cleanly; tests leave it unset so extra requests fail.
	Fallback *Reply `json:"fallback,omitempty"`
}

// Step is one expected chat request and its reply.
type Step struct {
	Expect Expect `json:"expect"`
	Reply  Reply  `json:"reply"`
}

// Expect lists what the request must look like. Empty fields match anything.
type Expect struct {
	Model            string `json:"model,omitempty"`
	LastUserContains string `json:"lastUserContains,omitempty"`
}

// Reply is either assistant text or one or more tool calls.
type Reply struct {
	Text      string     `json:"text,omitempty"`
	ToolCalls []ToolCall `json:"toolCalls,omitempty"`
	// Usage is the token count the reply reports. Nil reports one token in
	// and one out.
	Usage *Usage `json:"usage,omitempty"`
}

// Usage is the token count of one reply.
type Usage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

// tokens returns the reply's input and output token counts.
func (r Reply) tokens() (in, out int) {
	if r.Usage == nil {
		return 1, 1
	}
	return r.Usage.InputTokens, r.Usage.OutputTokens
}

// ToolCall is a function call the model makes.
type ToolCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// LoadFile reads a script from a JSON file.
func LoadFile(path string) (Script, error) {
	f, err := os.Open(path) //nolint:gosec // G304: test scripts are named by the test or the demo
	if err != nil {
		return Script{}, fmt.Errorf("open script: %w", err)
	}
	defer func() { _ = f.Close() }()
	s, err := Load(f)
	if err != nil {
		return Script{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// Load reads a script from JSON. Unknown fields are an error.
func Load(r io.Reader) (Script, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var s Script
	if err := dec.Decode(&s); err != nil {
		return Script{}, fmt.Errorf("decode script: %w", err)
	}
	var errs []error
	if len(s.Models) == 0 {
		errs = append(errs, errors.New("models must list at least one model"))
	}
	if s.Repeat && !s.Unordered {
		errs = append(errs, errors.New("repeat needs unordered"))
	}
	if fb := s.Fallback; fb != nil && (fb.Text != "") == (len(fb.ToolCalls) > 0) {
		errs = append(errs, errors.New("fallback: reply needs exactly one of text or toolCalls"))
	}
	for i, st := range s.Steps {
		hasText, hasCalls := st.Reply.Text != "", len(st.Reply.ToolCalls) > 0
		if hasText == hasCalls {
			errs = append(errs, fmt.Errorf("step %d: reply needs exactly one of text or toolCalls", i+1))
		}
		for _, tc := range st.Reply.ToolCalls {
			if tc.Name == "" {
				errs = append(errs, fmt.Errorf("step %d: tool call has no name", i+1))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return Script{}, fmt.Errorf("invalid script: %w", err)
	}
	return s, nil
}
