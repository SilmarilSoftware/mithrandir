// Package chat is the collection chat agent: its tool registry, the budgets
// that bound each turn, and the agent loop.
package chat

import (
	"bytes"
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

// The POC's per-message chat budgets, in bytes, converted to tokens with the
// same estimate as everything else (characters divided by 3). They bound one
// message, not the conversation, so they are a ceiling: NewBudget scales them
// down for windows smaller than pocWindow and never above. The prompt and
// the history are not capped: they use the whole window the provider has.
const (
	pocUserMessage  = 8 * 1024 / 3  // 8 KiB per user message
	pocToolArgument = 16 * 1024 / 3 // 16 KiB per tool call's input
	pocToolResult   = 32 * 1024 / 3 // 32 KiB per tool result
	// pocWindow is the prompt the POC's per-message budgets were set for,
	// 80 KiB: a smaller prompt gets them scaled down in proportion.
	pocWindow = 80 * 1024 / 3
)

// Budget bounds one chat turn. Token values are estimates from
// candidates.EstimateTokens. Nothing counts messages or tool calls: tokens
// bound the prompt (FitToolResults keeps a round within it, FitHistory the
// earlier turns) and MaxRounds bounds the turn.
type Budget struct {
	Window int // the model's context window, or candidates.DefaultWindow
	Fixed  int // the system prompt and tool definitions, sent on every call
	// Prompt is the most the model may be sent in one call: the window less
	// the answer reserve and estimate margin from candidates.NewBudget.
	Prompt int

	UserMessage  int // one user message
	ToolArgument int // one tool call's input
	ToolResult   int // one tool result
	// History is the room for messages before the last user message: the
	// prompt less the fixed prompt, a full user message and one full tool
	// result, so a turn never starts already out of space.
	History int
}

// NewBudget splits a context window of window tokens (candidates.DefaultWindow
// when unknown) for an agent whose system prompt and tool definitions take
// fixed tokens. Prompt and History grow with the window, however large; the
// per-message sizes are the POC's values times Prompt over pocWindow, at
// most the POC's values, so a 4k window gets about a tenth of them.
func NewBudget(window, fixed int) Budget {
	cb := candidates.NewBudget(window, fixed)
	prompt := max(0, cb.Window-cb.Reserve-cb.Margin)
	scale := func(poc int) int { return poc * min(prompt, pocWindow) / pocWindow }
	b := Budget{
		Window:       cb.Window,
		Fixed:        fixed,
		Prompt:       prompt,
		UserMessage:  scale(pocUserMessage),
		ToolArgument: scale(pocToolArgument),
		ToolResult:   scale(pocToolResult),
	}
	b.History = max(0, prompt-fixed-b.UserMessage-b.ToolResult)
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
// and the turns before it, shrunk to fit History. A turn is a user message and
// every message after it. When the turns do not fit as stored, they shed
// detail in three steps. Each step is taken turn by turn, oldest first, only
// until the turns fit, and the next step starts only once every turn has
// taken the one before:
//
//  1. Tool results keep only each item card's alias and title (compactTurn),
//     so the model still knows which items it showed and can pass their
//     aliases to a tool.
//  2. Tool calls and results go, leaving the user's message and the
//     assistant's text (textTurn).
//  3. Whole turns go.
//
// So what the user asked and what the model answered outlast the tool
// results behind them, and a turn is dropped only when even its text does not
// fit. A tool result is never sent without its call. The last user message is
// always kept; messages before the first user message never are. The system
// prompt is not a message and is never dropped. Persisted history is not
// changed. A turn calls it once on the stored conversation, before its own
// tool rounds are added, and then CheckPrompt before each model call.
func (b Budget) FitHistory(msgs []ai.Message) []ai.Message {
	turns, _, last := b.fit(msgs)
	if last < 0 {
		return nil
	}
	return append(slices.Concat(turns...), msgs[last])
}

// Kept is how much of an earlier turn FitHistory sends.
type Kept int

// What FitHistory keeps of an earlier turn, from the most to the least.
const (
	KeptAll    Kept = iota // the turn as stored
	KeptTitles             // its tool results cut to each card's alias and title
	KeptWords              // only the user's message and the assistant's text
	KeptNone               // nothing: the turn is left out
)

// fit is FitHistory's work: the turns before the last user message of msgs,
// which is at index last (-1 when msgs has none), shrunk to fit History, and
// how much of each turn it kept. A shrink step that leaves a turn no smaller
// does not count against it.
func (b Budget) fit(msgs []ai.Message) (turns [][]ai.Message, kept []Kept, last int) {
	last = -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == ai.RoleUser {
			last = i
			break
		}
	}
	if last < 0 {
		return nil, nil, -1
	}
	turns = splitTurns(msgs[:last])
	kept = make([]Kept, len(turns))
	cost := make([]int, len(turns))
	total := 0
	for i, t := range turns {
		cost[i] = turnTokens(t)
		total += cost[i]
	}
	drop := func([]ai.Message) []ai.Message { return nil }
	for step, shrink := range []func([]ai.Message) []ai.Message{compactTurn, textTurn, drop} {
		for i := 0; i < len(turns) && total > b.History; i++ {
			t := shrink(turns[i])
			c := turnTokens(t)
			if c < cost[i] {
				kept[i] = Kept(step + 1)
			}
			total += c - cost[i]
			turns[i], cost[i] = t, c
		}
	}
	return turns, kept, last
}

// Context is how the next message of a conversation would fill the chat
// model's context window: the budget, and what the earlier turns would send
// after FitHistory shrinks them, in estimated tokens.
type Context struct {
	Budget Budget
	// Words is the user's messages and the assistant's text; Tools is the
	// tool calls and results, such as search results.
	Words, Tools int
	// Turns is how much of each earlier turn would be sent, oldest first.
	Turns []Kept
}

// Context measures history, a stored conversation, as the turn answering
// its next message would send it.
func (b Budget) Context(history []ai.Message) Context {
	turns, kept, _ := b.fit(append(slices.Clip(history), ai.Message{Role: ai.RoleUser}))
	c := Context{Budget: b, Turns: kept}
	for _, t := range turns {
		for _, m := range t {
			n, words := messageTokens(m), messageTokens(ai.Message{Role: m.Role, Text: m.Text})
			if len(m.ToolCalls) == 0 && len(m.ToolResults) == 0 {
				words = n
			}
			c.Words += min(words, n)
			c.Tools += n - min(words, n)
		}
	}
	return c
}

// Used is the share of the room for the fixed prompt and earlier turns that
// the next message would fill, in percent. It is 100 once any earlier turn
// sheds detail, though what is left fits just under the room.
func (c Context) Used() int {
	room := c.Budget.Fixed + c.Budget.History
	if room <= 0 || c.Count(KeptAll) < len(c.Turns) {
		return 100
	}
	return min(100, (c.Budget.Fixed+c.Words+c.Tools)*100/room)
}

// Count is how many earlier turns are kept as k.
func (c Context) Count(k Kept) int {
	n := 0
	for _, t := range c.Turns {
		if t == k {
			n++
		}
	}
	return n
}

// splitTurns splits msgs into turns, each a user message and the messages
// after it up to the next user message. Messages before the first user
// message belong to no turn and are left out.
func splitTurns(msgs []ai.Message) [][]ai.Message {
	var turns [][]ai.Message
	for i, m := range msgs {
		switch {
		case m.Role == ai.RoleUser:
			turns = append(turns, msgs[i:i+1:i+1])
		case len(turns) > 0:
			turns[len(turns)-1] = append(turns[len(turns)-1], m)
		}
	}
	return turns
}

func turnTokens(turn []ai.Message) int {
	n := 0
	for _, m := range turn {
		n += messageTokens(m)
	}
	return n
}

// compactTurn is a turn whose tool results keep only each item card's alias
// and title (compactResult). Its user message, tool calls and replies are
// kept as they are.
func compactTurn(turn []ai.Message) []ai.Message {
	out := slices.Clone(turn)
	for i, m := range out {
		if len(m.ToolResults) == 0 {
			continue
		}
		m.ToolResults = slices.Clone(m.ToolResults)
		for j := range m.ToolResults {
			m.ToolResults[j].Output = compactResult(m.ToolResults[j].Output)
		}
		out[i] = m
	}
	return out
}

// textTurn is a turn without its tool calls and results: its user message
// and the assistant's text, joined into one reply so that roles still
// alternate. A turn with no text reply is its user message alone.
func textTurn(turn []ai.Message) []ai.Message {
	if len(turn) == 0 {
		return nil
	}
	var reply []string
	for _, m := range turn[1:] {
		if m.Role == ai.RoleAssistant && strings.TrimSpace(m.Text) != "" {
			reply = append(reply, m.Text)
		}
	}
	out := []ai.Message{turn[0]}
	if len(reply) > 0 {
		out = append(out, ai.Message{Role: ai.RoleAssistant, Text: strings.Join(reply, "\n\n")})
	}
	return out
}

// shortenedNote marks a tool result that compactResult cut.
const shortenedNote = "older result; cards cut to alias and title"

// compactResult cuts every item card in a tool result to its alias and
// title, "3 | Alien (1979, 117 min)", wherever the card sits in the result's
// JSON, and adds a "shortened" note to a result that is an object. A result
// with no card to cut, or that would not get shorter, comes back as it is.
func compactResult(out json.RawMessage) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber() // numbers come back exactly as they were
	var v any
	if dec.Decode(&v) != nil {
		return out
	}
	v, cut := shortenCards(v)
	if !cut {
		return out
	}
	if m, ok := v.(map[string]any); ok {
		m["shortened"] = shortenedNote
	}
	raw, err := json.Marshal(v)
	if err != nil || len(raw) >= len(out) {
		return out
	}
	return raw
}

// shortenCards cuts the item cards in every string of a decoded JSON value,
// reporting whether it cut any.
func shortenCards(v any) (any, bool) {
	cut := false
	switch x := v.(type) {
	case string:
		lines := strings.Split(x, "\n")
		for i, line := range lines {
			if short, ok := shortCard(line); ok {
				lines[i], cut = short, true
			}
		}
		return strings.Join(lines, "\n"), cut
	case map[string]any:
		for k, e := range x {
			if s, ok := shortenCards(e); ok {
				x[k], cut = s, true
			}
		}
	case []any:
		for i, e := range x {
			if s, ok := shortenCards(e); ok {
				x[i], cut = s, true
			}
		}
	}
	return v, cut
}

// shortCard cuts an item card, "3 | Alien (1979, 117 min) | Sci-Fi | ...",
// to its alias and title. ok is false for a line that is not a card, or is
// a card with nothing after its title.
func shortCard(line string) (string, bool) {
	alias, rest, ok := strings.Cut(line, " | ")
	if !ok || alias == "" || strings.Trim(alias, "0123456789") != "" {
		return line, false
	}
	title, _, ok := strings.Cut(rest, " | ")
	if !ok {
		return line, false
	}
	return alias + " | " + title, true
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
