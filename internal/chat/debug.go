package chat

import "github.com/SilmarilSoftware/mithrandir/internal/ai"

// KeepDebugTurns is how many of a user's most recent turns keep their debug,
// from which a Debug snapshot copies the turns of one conversation.
const KeepDebugTurns = 50

// TurnDebug is what one turn sent to the model, for the admin's Debug
// snapshots. Every round with tools sent System, the tools named in Tools, and
// Messages followed by the replies and results of the rounds before it, so
// the conversation is stored once rather than once per round.
type TurnDebug struct {
	System string   `json:"system"`
	Tools  []string `json:"tools"`
	// Messages are the conversation after budgeting, as the first round
	// sent it.
	Messages []ai.Message `json:"messages"`
	// Window and History are the turn's budget: the model's context window
	// and the room it left for earlier turns, both in tokens. Turns saved
	// before they were recorded have neither.
	Window  int          `json:"window,omitempty"`
	History int          `json:"history,omitempty"`
	Rounds  []RoundDebug `json:"rounds"`
	Error   string       `json:"error,omitempty"`
}

// RoundDebug is one model call of a turn.
type RoundDebug struct {
	// Request is set for a call that did not send the conversation: the
	// last-try draft call, sent without tools and with a schema.
	Request []ai.Message `json:"request,omitempty"`
	Reply   ai.Message   `json:"reply"`
	// Results answer the reply's tool calls, as the next round sent them.
	Results []ai.ToolResult `json:"results,omitempty"`
	Usage   UsageDebug      `json:"usage"`
}

// UsageDebug is the token count of one call, as the provider reported it.
type UsageDebug struct {
	InputTokens      int `json:"inputTokens"`
	OutputTokens     int `json:"outputTokens"`
	CacheReadTokens  int `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens int `json:"cacheWriteTokens,omitempty"`
}

func (d *TurnDebug) round(request []ai.Message, reply ai.Message, u ai.Usage) {
	d.Rounds = append(d.Rounds, RoundDebug{Request: request, Reply: reply,
		Usage: UsageDebug{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens}})
}

func (d *TurnDebug) results(r []ai.ToolResult) {
	if n := len(d.Rounds); n > 0 {
		d.Rounds[n-1].Results = r
	}
}
