// Package chat is the collection chat agent: its tool registry, the budgets
// that bound each turn, and the agent loop.
package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
)

// The POC's chat budgets, in bytes, converted to tokens with the same
// estimate as everything else (characters divided by 3). They were set for
// large cloud models, so they are the ceiling: NewBudget scales them down for
// smaller windows and never above.
const (
	pocUserMessage  = 8 * 1024 / 3  // 8 KiB per user message
	pocToolArgument = 16 * 1024 / 3 // 16 KiB per tool call's input
	pocToolResult   = 32 * 1024 / 3 // 32 KiB per tool result
	pocHistory      = 64 * 1024 / 3 // 64 KiB of earlier messages
	pocPrompt       = 80 * 1024 / 3 // 80 KiB for the whole prompt

	// A count, so it does not scale with the window. The POC also capped
	// tool calls per model response at 4; that cap is gone, because GPT-6
	// models pass it looking up a handful of films at once and the prompt
	// is what needs bounding: FitToolResults keeps a round's results within
	// it, and MaxRounds bounds the turn.
	pocHistoryMessages = 48 // messages sent, the last user message included
)

// Budget bounds one chat turn. Token values are estimates from
// candidates.EstimateTokens.
type Budget struct {
	Window int // the model's context window, or candidates.DefaultWindow
	Fixed  int // the system prompt and tool definitions, sent on every call
	// Prompt is the most the model may be sent in one call: the window less
	// the answer reserve and estimate margin from candidates.NewBudget, and
	// at most the POC's 80 KiB.
	Prompt int

	UserMessage  int // one user message
	ToolArgument int // one tool call's input
	ToolResult   int // one tool result
	// History is the room for messages before the last user message. It is
	// the POC's share of Prompt, but always leaves room for the fixed
	// prompt, a full user message and one full tool result, so a turn never
	// starts already out of space.
	History         int
	HistoryMessages int // messages sent, the last user message included
}

// NewBudget scales the POC's budgets to a context window of window tokens
// (candidates.DefaultWindow when unknown) for an agent whose system prompt
// and tool definitions take fixed tokens. Each size is the POC's value times
// Prompt over the POC's prompt cap, so a large window gets exactly the POC's
// values and a 4k window about a tenth of them.
func NewBudget(window, fixed int) Budget {
	cb := candidates.NewBudget(window, fixed)
	prompt := min(pocPrompt, max(0, cb.Window-cb.Reserve-cb.Margin))
	scale := func(poc int) int { return poc * prompt / pocPrompt }
	b := Budget{
		Window:          cb.Window,
		Fixed:           fixed,
		Prompt:          prompt,
		UserMessage:     scale(pocUserMessage),
		ToolArgument:    scale(pocToolArgument),
		ToolResult:      scale(pocToolResult),
		HistoryMessages: pocHistoryMessages,
	}
	b.History = max(0, min(scale(pocHistory), prompt-fixed-b.UserMessage-b.ToolResult))
	return b
}

// ErrOverBudget is wrapped by every OverBudgetError.
var ErrOverBudget = errors.New("chat: over budget")

// ErrEmptyMessage is returned for a user message with no text, or with text
// that is not valid UTF-8.
var ErrEmptyMessage = errors.New("type a message first")

// OverBudgetError says what part of a turn went over its budget. Its message
// is written for the user and can be shown in the UI as is.
type OverBudgetError struct {
	What   string // "message" or "prompt"
	Tokens int    // the estimate
	Limit  int
	Chars  int // the user's message length, for "message"
}

func (e *OverBudgetError) Error() string {
	const hint = "or pick a model with a larger context window."
	switch e.What {
	case "message":
		return fmt.Sprintf("Your message is %s characters, and this model takes at most %s. Shorten it, %s",
			thousands(e.Chars), thousands(e.Limit*3), hint)
	default:
		return "This conversation no longer fits the model's context window. Start a new conversation, " + hint
	}
}

func (e *OverBudgetError) Unwrap() error { return ErrOverBudget }

// CheckUserMessage checks a message the user typed before it is saved or
// sent.
func (b Budget) CheckUserMessage(text string) error {
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return ErrEmptyMessage
	}
	if n := candidates.EstimateTokens(text); n > b.UserMessage {
		return &OverBudgetError{What: "message", Tokens: n, Limit: b.UserMessage, Chars: utf8.RuneCountInString(text)}
	}
	return nil
}

// ToolCallError returns nil when a tool call may run, or else the
// {"error": ...} result the model reads in its place: an input over
// ToolArgument is refused. It does not end the turn; the model reads the
// result and can try again.
func (b Budget) ToolCallError(c ai.ToolCall) json.RawMessage {
	if n := candidates.EstimateTokens(string(c.Input)); n > b.ToolArgument {
		return errorJSON(fmt.Sprintf("input too large: about %d tokens, limit %d; send a shorter input", n, b.ToolArgument))
	}
	return nil
}

// FitToolResult returns out, or, when out is over the tool result budget, a
// short {"error": ...} result that tells the model to ask for less. The
// model reads it like any other tool error and can try again.
func (b Budget) FitToolResult(out json.RawMessage) json.RawMessage {
	n := candidates.EstimateTokens(string(out))
	if n <= b.ToolResult {
		return out
	}
	msg := fmt.Sprintf("result too large: about %d tokens, limit %d; narrow the filters or ask for fewer items", n, b.ToolResult)
	return errorJSON(msg)
}

// FitToolResults returns the results of one round, with the largest ones
// replaced by a short error until msgs, which end with the calls, and the
// results fit Prompt. Each result already fits ToolResult, but several can
// still fill a small window together; a result that does not fit tells the
// model to ask again for less, instead of the turn failing on the next
// CheckPrompt.
func (b Budget) FitToolResults(msgs []ai.Message, results []ai.ToolResult) []ai.ToolResult {
	noRoom := errorJSON("no room left for this result in this reply; ask again for fewer items, or answer with what you have")
	results = slices.Clone(results)
	for b.CheckPrompt(append(slices.Clip(msgs), ai.Message{Role: ai.RoleTool, ToolResults: results})) != nil {
		largest := -1
		for i, r := range results {
			if len(r.Output) > len(noRoom) && (largest < 0 || len(r.Output) > len(results[largest].Output)) {
				largest = i
			}
		}
		if largest < 0 {
			break // CheckPrompt before the next call ends the turn
		}
		results[largest].Output = noRoom
	}
	return results
}

// FitHistory returns the messages to send for a turn: the last user message
// and as many whole turns before it as fit History and HistoryMessages,
// newest first. A turn is a user message and every message after it, so a
// tool result is never sent without its call. Older turns are dropped first;
// the last user message is always kept. The system prompt is not a message
// and is never dropped. Persisted history is not changed. A turn calls it once
// on the stored conversation, before its own tool rounds are added, and then
// CheckPrompt before each model call.
func (b Budget) FitHistory(msgs []ai.Message) []ai.Message {
	last := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == ai.RoleUser {
			last = i
			break
		}
	}
	if last < 0 {
		return nil
	}
	start, used := last, 0
	for i := last - 1; i >= 0; i-- {
		used += messageTokens(msgs[i])
		if used > b.History || last-i+1 > b.HistoryMessages {
			break
		}
		if msgs[i].Role == ai.RoleUser {
			start = i
		}
	}
	return msgs[start : last+1]
}

// CheckPrompt checks that the fixed prompt and msgs, which include any tool
// rounds of this turn, fit Prompt. Call it before each model call.
func (b Budget) CheckPrompt(msgs []ai.Message) error {
	n := b.Fixed
	for _, m := range msgs {
		n += messageTokens(m)
	}
	if n > b.Prompt {
		return &OverBudgetError{What: "prompt", Tokens: n, Limit: b.Prompt}
	}
	return nil
}

// messageTokens estimates a message as its JSON form, which counts its text,
// tool calls and tool results alike.
func messageTokens(m ai.Message) int {
	raw, _ := json.Marshal(m) // ai.Message holds only strings and raw JSON
	return candidates.EstimateTokens(string(raw))
}

// thousands formats n with comma separators: 12345 is "12,345".
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
