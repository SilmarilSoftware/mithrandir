package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
)

func TestNewBudget(t *testing.T) {
	tests := []struct {
		window, fixed int
		want          Budget
	}{
		// Unknown windows are 4,096 tokens, as for categorize.
		{0, 600, Budget{Window: 4096, Fixed: 600, Prompt: 2868, UserMessage: 286, ToolArgument: 573, ToolResult: 1147, History: 835}},
		{4096, 600, Budget{Window: 4096, Fixed: 600, Prompt: 2868, UserMessage: 286, ToolArgument: 573, ToolResult: 1147, History: 835}},
		{32768, 1500, Budget{Window: 32768, Fixed: 1500, Prompt: 22939, UserMessage: 2293, ToolArgument: 4587, ToolResult: 9175, History: 9971}},
		// Large windows keep the POC's per-message values, and the prompt and
		// history use the whole window, with no POC ceiling.
		{131072, 1500, Budget{Window: 131072, Fixed: 1500, Prompt: 91751, UserMessage: 2730, ToolArgument: 5461, ToolResult: 10922, History: 76599}},
		{262144, 1000, Budget{Window: 262144, Fixed: 1000, Prompt: 183502, UserMessage: 2730, ToolArgument: 5461, ToolResult: 10922, History: 168850}},
		// A fixed prompt larger than the window leaves no history, never a negative one.
		{2048, 5000, Budget{Window: 2048, Fixed: 5000, Prompt: 1332, UserMessage: 133, ToolArgument: 266, ToolResult: 532, History: 0}},
	}
	for _, tt := range tests {
		if got := NewBudget(tt.window, tt.fixed); got != tt.want {
			t.Errorf("NewBudget(%d, %d) =\n %+v, want\n %+v", tt.window, tt.fixed, got, tt.want)
		}
	}
}

func TestCheckUserMessage(t *testing.T) {
	small, large := NewBudget(4096, 600), NewBudget(131072, 1500)
	tests := []struct {
		name    string
		budget  Budget
		text    string
		wantErr error
	}{
		{"short message on 4k", small, "Make me a collection of 80s heist films.", nil},
		{"at the 4k limit", small, strings.Repeat("a", 286*3), nil},
		{"over the 4k limit", small, strings.Repeat("a", 286*3+1), ErrOverBudget},
		{"same message fits a large window", large, strings.Repeat("a", 286*3+1), nil},
		{"at the POC limit", large, strings.Repeat("a", 2730*3), nil},
		{"over the POC limit", large, strings.Repeat("a", 2730*3+1), ErrOverBudget},
		{"empty", large, "", ErrEmptyMessage},
		{"only spaces", large, " \n\t ", ErrEmptyMessage},
		{"invalid UTF-8", large, "caf\xe9", ErrEmptyMessage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.budget.CheckUserMessage(tt.text)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("CheckUserMessage = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestOverBudgetErrorIsReadable(t *testing.T) {
	err := NewBudget(4096, 600).CheckUserMessage(strings.Repeat("a", 1000))
	var over *OverBudgetError
	if !errors.As(err, &over) {
		t.Fatalf("error %v is not an *OverBudgetError", err)
	}
	if over.Limit != 286 || over.Tokens != 334 {
		t.Errorf("tokens %d limit %d, want 334 and 286", over.Tokens, over.Limit)
	}
	msg := err.Error()
	for _, want := range []string{"1,000 characters", "858", "larger context window"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q does not mention %q", msg, want)
		}
	}
}

func toolCall(n int, input string) ai.ToolCall {
	return ai.ToolCall{ID: fmt.Sprint("c", n), Name: "filter_library", Input: json.RawMessage(input)}
}

func calls(n, inputChars int) []ai.ToolCall {
	input := `{"q":"` + strings.Repeat("x", max(0, inputChars-8)) + `"}`
	out := make([]ai.ToolCall, n)
	for i := range out {
		out[i] = toolCall(i, input)
	}
	return out
}

func TestToolCallError(t *testing.T) {
	small, large := NewBudget(4096, 600), NewBudget(131072, 1500)
	tests := []struct {
		name   string
		budget Budget
		call   ai.ToolCall
		ok     bool
	}{
		{"empty input", small, toolCall(0, `{}`), true},
		{"argument at the 4k limit", small, calls(1, 573*3)[0], true},
		{"argument over the 4k limit", small, calls(1, 573*3+1)[0], false},
		{"same argument on a large window", large, calls(1, 573*3+1)[0], true},
		{"argument over the POC limit", large, calls(1, 5461*3+1)[0], false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.budget.ToolCallError(tt.call)
			if tt.ok {
				if got != nil {
					t.Fatalf("ToolCallError = %s, want the call to run", got)
				}
				return
			}
			var tool struct{ Error string }
			if err := json.Unmarshal(got, &tool); err != nil || !strings.Contains(tool.Error, "input too large") {
				t.Fatalf("ToolCallError = %s, want an input too large error", got)
			}
		})
	}
}

func TestFitToolResults(t *testing.T) {
	small := NewBudget(4096, 600) // Prompt 2868, ToolResult 1147
	result := func(i, chars int) ai.ToolResult {
		return ai.ToolResult{ID: fmt.Sprint("c", i), Name: "filter_library", Output: json.RawMessage(`"` + strings.Repeat("x", chars) + `"`)}
	}
	msgs := []ai.Message{user("Holiday films"), {Role: ai.RoleAssistant, ToolCalls: calls(3, 20)}}
	tests := []struct {
		name     string
		results  []ai.ToolResult
		replaced []int
	}{
		{"all fit", []ai.ToolResult{result(0, 300), result(1, 300), result(2, 300)}, nil},
		// Each fits ToolResult, but the three together are over Prompt:
		// the largest goes first, and only as many as needed.
		{"largest replaced first", []ai.ToolResult{result(0, 3000), result(1, 3300), result(2, 3000)}, []int{1}},
		{"several replaced", []ai.ToolResult{result(0, 3400), result(1, 3300), result(2, 3200)}, []int{0, 1}},
	}
	// Results already as short as the note are kept, even when the prompt
	// is over without them: CheckPrompt then ends the turn.
	t.Run("nothing left to replace", func(t *testing.T) {
		over := append(slices.Clone(msgs), user(strings.Repeat("y", small.Prompt*3)))
		in := []ai.ToolResult{result(0, 10), result(1, 10)}
		got := small.FitToolResults(over, in)
		if !slices.EqualFunc(got, in, func(a, b ai.ToolResult) bool { return string(a.Output) == string(b.Output) }) {
			t.Errorf("results = %+v, want them unchanged", got)
		}
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := small.FitToolResults(msgs, tt.results)
			if err := small.CheckPrompt(append(slices.Clone(msgs), ai.Message{Role: ai.RoleTool, ToolResults: got})); err != nil {
				t.Fatalf("results still over the prompt: %v", err)
			}
			for i, r := range got {
				if r.ID != tt.results[i].ID {
					t.Fatalf("result %d has ID %s, want %s", i, r.ID, tt.results[i].ID)
				}
				replaced := slices.Contains(tt.replaced, i)
				if replaced != strings.Contains(string(r.Output), "no room left") {
					t.Errorf("result %d = %.60s, replaced want %v", i, r.Output, replaced)
				}
				if !replaced && string(r.Output) != string(tt.results[i].Output) {
					t.Errorf("result %d changed", i)
				}
			}
			if string(tt.results[0].Output) != string(result(0, len(tt.results[0].Output)-2).Output) {
				t.Error("FitToolResults changed its argument")
			}
		})
	}
}

func TestFitToolResult(t *testing.T) {
	small, large := NewBudget(4096, 600), NewBudget(131072, 1500)
	result := func(chars int) json.RawMessage {
		return json.RawMessage(`{"cards":"` + strings.Repeat("x", chars-12) + `"}`)
	}
	tests := []struct {
		name   string
		budget Budget
		out    json.RawMessage
		kept   bool
	}{
		{"small result", small, result(300), true},
		{"at the 4k limit", small, result(1147 * 3), true},
		{"over the 4k limit", small, result(1147*3 + 1), false},
		{"same result on a large window", large, result(1147*3 + 1), true},
		{"over the POC limit", large, result(10922*3 + 1), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.budget.FitToolResult(tt.out)
			if tt.kept {
				if string(got) != string(tt.out) {
					t.Fatalf("result changed, want it kept")
				}
				return
			}
			var tool struct{ Error string }
			if err := json.Unmarshal(got, &tool); err != nil || !strings.Contains(tool.Error, "too large") {
				t.Fatalf("FitToolResult = %s, want a tool error", got)
			}
			if len(got) > tt.budget.ToolResult*3 {
				t.Fatalf("the error itself is over budget: %d chars", len(got))
			}
		})
	}
}

func user(text string) ai.Message      { return ai.Message{Role: ai.RoleUser, Text: text} }
func assistant(text string) ai.Message { return ai.Message{Role: ai.RoleAssistant, Text: text} }

// conversation is n turns, each a user message, a tool call, its result and
// an answer, every message carrying about size characters of text.
func conversation(n, size int) []ai.Message {
	var msgs []ai.Message
	text := strings.Repeat("y", size)
	for i := range n {
		msgs = append(msgs,
			user(fmt.Sprint(i, text)),
			ai.Message{Role: ai.RoleAssistant, ToolCalls: []ai.ToolCall{toolCall(i, `{}`)}},
			ai.Message{Role: ai.RoleTool, ToolResults: []ai.ToolResult{{ID: fmt.Sprint("c", i), Name: "filter_library", Output: json.RawMessage(`"` + text + `"`)}}},
			assistant(fmt.Sprint(i, text)),
		)
	}
	return msgs
}

// turnShapes describes the turns FitHistory kept before the last message,
// oldest first: F for a turn as stored, C for one whose tool results were
// shortened, T for one cut to its text.
func turnShapes(t *testing.T, kept []ai.Message) string {
	t.Helper()
	var b strings.Builder
	for _, turn := range splitTurns(kept[:len(kept)-1]) {
		shape := "T"
		for _, m := range turn {
			if m.Role == ai.RoleTool {
				shape = "F"
				for _, r := range m.ToolResults {
					if strings.Contains(string(r.Output), shortenedNote) {
						shape = "C"
					}
				}
			}
		}
		b.WriteString(shape)
	}
	return b.String()
}

// checkFitted checks what holds for every history FitHistory returns: it
// ends with the last user message and starts with a user message, fits
// History unless only the last message is left, sends every tool result
// right after its call, and keeps the newest turns' questions in order.
func checkFitted(t *testing.T, b Budget, all, got []ai.Message) {
	t.Helper()
	if len(got) == 0 || got[len(got)-1].Text != all[len(all)-1].Text || got[len(got)-1].Role != ai.RoleUser {
		t.Fatalf("the last user message was dropped: %+v", got)
	}
	if got[0].Role != ai.RoleUser {
		t.Errorf("history starts with a %s message, want a whole turn", got[0].Role)
	}
	if n := turnTokens(got[:len(got)-1]); len(got) > 1 && n > b.History {
		t.Errorf("history is about %d tokens, over its %d", n, b.History)
	}
	for i, m := range got {
		for _, r := range m.ToolResults {
			if i == 0 || !slices.ContainsFunc(got[i-1].ToolCalls, func(c ai.ToolCall) bool { return c.ID == r.ID }) {
				t.Errorf("result %s is not sent right after its call", r.ID)
			}
		}
	}
	var asked, keptAsked []string
	for _, m := range all {
		if m.Role == ai.RoleUser {
			asked = append(asked, m.Text)
		}
	}
	for _, m := range got {
		if m.Role == ai.RoleUser {
			keptAsked = append(keptAsked, m.Text)
		}
	}
	if !slices.Equal(keptAsked, asked[len(asked)-len(keptAsked):]) {
		t.Errorf("kept questions %q, want the newest of %q in order", keptAsked, asked)
	}
}

func TestFitHistory(t *testing.T) {
	small, large := NewBudget(4096, 600), NewBudget(131072, 1500)
	tests := []struct {
		name   string
		budget Budget
		msgs   []ai.Message
		want   string // turnShapes of the result
	}{
		{"empty", small, nil, ""},
		{"short conversation fits", small, conversation(2, 50), "FF"},
		// Every older turn loses its tool round before any turn is dropped,
		// and then only as many turns go as must.
		{"4k sheds only as many tool rounds as it must", small, conversation(5, 100), "TFFFF"},
		{"4k sheds tool rounds, then the oldest turns", small, conversation(10, 100), "TTTTTTTTT"},
		{"large window keeps them all", large, conversation(10, 100), "FFFFFFFFFF"},
		// A large window has no message count cap.
		{"many short turns all fit", large, conversation(60, 10), strings.Repeat("F", 60)},
		{"last user message kept even over budget", small, conversation(3, 4000), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs := append(slices.Clone(tt.msgs), user("and now?"))
			got := tt.budget.FitHistory(msgs)
			checkFitted(t, tt.budget, msgs, got)
			if shapes := turnShapes(t, got); shapes != tt.want {
				t.Errorf("kept turns %q, want %q", shapes, tt.want)
			}
			if strings.HasSuffix(tt.want, "F") && !equalTail(got[len(got)-5:len(got)-1], tt.msgs) {
				t.Errorf("the newest turn was not kept as stored")
			}
		})
	}
}

// cardsResult is a filter_library result of n item cards from alias first,
// each with a summary of about 400 characters, as chat sends on a large
// window.
func cardsResult(first, n int) json.RawMessage {
	lines := make([]string, n)
	for i := range n {
		lines[i] = fmt.Sprintf("%d | Movie %d (1990, 101 min) | Comedy, Family | dir. Someone | Actor A, Actor B, Actor C | %s",
			first+i, first+i, strings.Repeat("A family gets snowed in. ", 16))
	}
	raw, _ := json.Marshal(map[string]any{"total": 99, "cards": strings.Join(lines, "\n"), "nextOffset": first + n})
	return raw
}

// The Christmas chat Mike hit on 2026-12-20: a first turn whose searches
// filled most of the history room, a reply suggesting three movies, and
// "Let's add all 3". The whole first turn was dropped, so the model could
// not tell what "all 3" meant. Now the searches shrink first, and the
// question and the reply are always sent.
func TestFitHistoryKeepsRepliesWhenToolResultsAreLarge(t *testing.T) {
	turn := []ai.Message{
		user("Which movies are missing from Christmas?"),
		{Role: ai.RoleAssistant, ToolCalls: []ai.ToolCall{toolCall(1, `{"collection":"Christmas"}`), toolCall(2, `{"query":"holiday"}`)}},
		{Role: ai.RoleTool, ToolResults: []ai.ToolResult{
			{ID: "c1", Name: "filter_library", Output: cardsResult(1, 40)},
			{ID: "c2", Name: "search_library", Output: cardsResult(41, 40)},
		}},
		assistant("I found three to add: Movie 40 (1990), Movie 41 (1990) and Movie 43 (1990). Add all three?"),
	}
	reply := turn[3].Text
	tests := []struct {
		name   string
		budget Budget
		want   string
	}{
		// About 14,000 tokens of cards: over the room of a 32k window.
		{"32k window shortens the cards", NewBudget(32768, 1000), "C"},
		{"4k window keeps only the text", NewBudget(4096, 600), "T"},
		{"256k window keeps it all", NewBudget(262144, 1000), "F"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs := append(slices.Clone(turn), user("Let's add all 3"))
			got := tt.budget.FitHistory(msgs)
			checkFitted(t, tt.budget, msgs, got)
			if shapes := turnShapes(t, got); shapes != tt.want {
				t.Fatalf("kept turns %q, want %q", shapes, tt.want)
			}
			if got[0].Text != turn[0].Text || got[len(got)-2].Text != reply {
				t.Errorf("sent %+v, want the first question and the reply naming the three movies", got)
			}
			if tt.want != "C" {
				return
			}
			out := string(got[2].ToolResults[0].Output)
			if !strings.Contains(out, `39 | Movie 39 (1990, 101 min)\n40 | Movie 40 (1990, 101 min)`) || strings.Contains(out, "snowed in") {
				t.Errorf("shortened result = %.300s, want each card cut to its alias and title", out)
			}
			var r struct {
				Total      int `json:"total"`
				NextOffset int `json:"nextOffset"`
			}
			if err := json.Unmarshal([]byte(out), &r); err != nil || r.Total != 99 || r.NextOffset != 41 {
				t.Errorf("shortened result = %+v, %v; want its other fields kept", r, err)
			}
			if string(turn[2].ToolResults[0].Output) != string(cardsResult(1, 40)) {
				t.Error("FitHistory changed the stored messages")
			}
		})
	}
}

func TestCompactResult(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"cards in a field", `{"cards":"1 | Alien (1979, 117 min) | Sci-Fi, Horror | dir. Ridley Scott | Sigourney Weaver, Tom Skerritt\n2 | Heat (1995, 170 min) | Crime | dir. Michael Mann | Al Pacino, Robert De Niro"}`,
			`{"cards":"1 | Alien (1979, 117 min)\n2 | Heat (1995, 170 min)","shortened":"` + shortenedNote + `"}`},
		{"cards in nested groups", `{"groups":[{"type":"director","items":"7 | Alien (1979, 117 min) | Sci-Fi, Horror | dir. Ridley Scott | Sigourney Weaver, Tom Skerritt, John Hurt"}]}`,
			`{"groups":[{"items":"7 | Alien (1979, 117 min)","type":"director"}],"shortened":"` + shortenedNote + `"}`},
		{"titles only are left alone", `{"items":"7 | Alien (1979)\n8 | Heat (1995)"}`, `{"items":"7 | Alien (1979)\n8 | Heat (1995)"}`},
		{"collections are not cards", `{"collections":"Kung Fu | 12 movies | e.g. Enter the Dragon (1973)"}`, `{"collections":"Kung Fu | 12 movies | e.g. Enter the Dragon (1973)"}`},
		{"a short cut that would not save room is left alone", `{"cards":"1 | Alien (1979) | Sci-Fi"}`, `{"cards":"1 | Alien (1979) | Sci-Fi"}`},
		{"an error is left alone", `{"error":"no item has the alias 9"}`, `{"error":"no item has the alias 9"}`},
		{"not JSON", `not json`, `not json`},
		{"big numbers stay exact", `{"cards":"1 | Alien (1979, 117 min) | Sci-Fi, Horror | dir. Ridley Scott | Sigourney Weaver, Tom Skerritt, John Hurt","id":12345678901234567890}`,
			`{"cards":"1 | Alien (1979, 117 min)","id":12345678901234567890,"shortened":"` + shortenedNote + `"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(compactResult(json.RawMessage(tt.in))); got != tt.want {
				t.Errorf("compactResult =\n %s\nwant\n %s", got, tt.want)
			}
		})
	}
}

func equalTail(kept, all []ai.Message) bool {
	if len(kept) > len(all) {
		return false
	}
	tail := all[len(all)-len(kept):]
	for i := range kept {
		if kept[i].Text != tail[i].Text || kept[i].Role != tail[i].Role {
			return false
		}
	}
	return true
}

func TestCheckPrompt(t *testing.T) {
	small, large := NewBudget(4096, 600), NewBudget(131072, 1500)
	tests := []struct {
		name   string
		budget Budget
		msgs   []ai.Message
		ok     bool
	}{
		{"fitted history on 4k", small, small.FitHistory(append(conversation(20, 100), user("hi"))), true},
		{"unfitted history on 4k", small, append(conversation(20, 100), user("hi")), false},
		{"same history on a large window", large, append(conversation(20, 100), user("hi")), true},
		{"tool rounds past the prompt", large, append(conversation(1, 10), ai.Message{Role: ai.RoleTool, ToolResults: []ai.ToolResult{{Output: json.RawMessage(`"` + strings.Repeat("z", large.Prompt*3) + `"`)}}}), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.budget.CheckPrompt(tt.msgs)
			if (err == nil) != tt.ok {
				t.Fatalf("CheckPrompt = %v, want ok=%v", err, tt.ok)
			}
			if err != nil && !errors.Is(err, ErrOverBudget) {
				t.Fatalf("error %v is not ErrOverBudget", err)
			}
		})
	}
}

func TestContext(t *testing.T) {
	small, large := NewBudget(4096, 600), NewBudget(131072, 1500)
	tests := []struct {
		name      string
		budget    Budget
		msgs      []ai.Message
		want      []Kept
		wantFull  bool // Used is 100
		wantTools bool // some tool calls or results are still sent
	}{
		{"empty", small, nil, []Kept{}, false, false},
		{"short conversation sends every turn whole", small, conversation(2, 50), []Kept{KeptAll, KeptAll}, false, true},
		{"4k sheds the oldest tool rounds first", small, conversation(5, 100), []Kept{KeptWords, KeptAll, KeptAll, KeptAll, KeptAll}, true, true},
		{"4k then leaves the oldest turns out", small, conversation(10, 100), []Kept{KeptNone, KeptWords, KeptWords, KeptWords, KeptWords, KeptWords, KeptWords, KeptWords, KeptWords, KeptWords}, true, false},
		{"large window keeps them all", large, conversation(10, 100), slices.Repeat([]Kept{KeptAll}, 10), false, true},
		// A turn only of words has nothing to shed but itself.
		{"words alone count as words", small, []ai.Message{user("hi"), assistant("hello")}, []Kept{KeptAll}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := tt.budget.Context(tt.msgs)
			if !slices.Equal(c.Turns, tt.want) && (len(c.Turns) != 0 || len(tt.want) != 0) {
				t.Errorf("Turns = %v, want %v", c.Turns, tt.want)
			}
			// What Context counts is what the next turn would send.
			sent := tt.budget.FitHistory(append(slices.Clone(tt.msgs), user("")))
			if n := turnTokens(sent[:len(sent)-1]); c.Words+c.Tools != n {
				t.Errorf("Words %d + Tools %d = %d, want the %d tokens FitHistory sends", c.Words, c.Tools, c.Words+c.Tools, n)
			}
			if (c.Tools > 0) != tt.wantTools {
				t.Errorf("Tools = %d, want tools sent %v", c.Tools, tt.wantTools)
			}
			if used := c.Used(); (used == 100) != tt.wantFull || used < 0 || used > 100 {
				t.Errorf("Used = %d, want full %v", used, tt.wantFull)
			}
			if c.Count(KeptAll)+c.Count(KeptTitles)+c.Count(KeptWords)+c.Count(KeptNone) != len(c.Turns) {
				t.Errorf("counts do not add up to %d turns", len(c.Turns))
			}
		})
	}
}

// The Christmas chat of TestFitHistoryKeepsRepliesWhenToolResultsAreLarge,
// measured before its next message: on 32k the searches keep their titles.
func TestContextCountsShortenedSearches(t *testing.T) {
	turn := []ai.Message{
		user("Which movies are missing from Christmas?"),
		{Role: ai.RoleAssistant, ToolCalls: []ai.ToolCall{toolCall(1, `{"collection":"Christmas"}`)}},
		{Role: ai.RoleTool, ToolResults: []ai.ToolResult{{ID: "c1", Name: "filter_library", Output: cardsResult(1, 80)}}},
		assistant("I found three to add."),
	}
	c := NewBudget(32768, 1000).Context(turn)
	if !slices.Equal(c.Turns, []Kept{KeptTitles}) || c.Count(KeptTitles) != 1 {
		t.Fatalf("Turns = %v, want the search cut to titles", c.Turns)
	}
	if c.Tools == 0 || c.Words == 0 || c.Used() != 100 {
		t.Errorf("Context = words %d, tools %d, used %d; want both sent, and full once a turn shed detail", c.Words, c.Tools, c.Used())
	}
}

func TestContextUsedWithNoRoom(t *testing.T) {
	if got := (Context{}).Used(); got != 100 {
		t.Errorf("Used with no room = %d, want 100", got)
	}
}
