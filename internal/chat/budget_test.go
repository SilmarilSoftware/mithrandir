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
		{0, 600, Budget{Window: 4096, Fixed: 600, Prompt: 2868, UserMessage: 286, ToolArgument: 573, ToolResult: 1147, History: 835, HistoryMessages: 48}},
		{4096, 600, Budget{Window: 4096, Fixed: 600, Prompt: 2868, UserMessage: 286, ToolArgument: 573, ToolResult: 1147, History: 835, HistoryMessages: 48}},
		{32768, 1500, Budget{Window: 32768, Fixed: 1500, Prompt: 22939, UserMessage: 2293, ToolArgument: 4587, ToolResult: 9175, History: 9971, HistoryMessages: 48}},
		// Large windows keep the POC's values.
		{131072, 1500, Budget{Window: 131072, Fixed: 1500, Prompt: 27306, UserMessage: 2730, ToolArgument: 5461, ToolResult: 10922, History: 12154, HistoryMessages: 48}},
		// A fixed prompt larger than the window leaves no history, never a negative one.
		{2048, 5000, Budget{Window: 2048, Fixed: 5000, Prompt: 1332, UserMessage: 133, ToolArgument: 266, ToolResult: 532, History: 0, HistoryMessages: 48}},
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

func TestFitHistory(t *testing.T) {
	small, large := NewBudget(4096, 600), NewBudget(131072, 1500)
	tests := []struct {
		name      string
		budget    Budget
		msgs      []ai.Message
		wantTurns int // whole turns kept, counted from the end
	}{
		{"empty", small, nil, 0},
		{"short conversation fits", small, conversation(2, 50), 2},
		{"4k keeps only recent turns", small, conversation(10, 100), 4},
		{"large window keeps them all", large, conversation(10, 100), 10},
		{"message count cap", large, conversation(20, 10), 11},
		{"last user message kept even over budget", small, conversation(3, 4000), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msgs := append(slices.Clone(tt.msgs), user("and now?"))
			got := tt.budget.FitHistory(msgs)
			if len(got) == 0 || got[len(got)-1].Text != "and now?" {
				t.Fatalf("the last user message was dropped: %+v", got)
			}
			if got[0].Role != ai.RoleUser {
				t.Errorf("history starts with a %s message, want a whole turn", got[0].Role)
			}
			if turns := (len(got) - 1) / 4; turns != tt.wantTurns || (len(got)-1)%4 != 0 {
				t.Errorf("kept %d messages, want %d whole turns plus the last message", len(got), tt.wantTurns)
			}
			if tt.wantTurns > 0 && !equalTail(got[:len(got)-1], tt.msgs) {
				t.Errorf("did not keep the newest turns in order")
			}
			if len(got) > tt.budget.HistoryMessages {
				t.Errorf("kept %d messages, cap is %d", len(got), tt.budget.HistoryMessages)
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
		{"tool rounds past the cap", large, append(conversation(1, 10), ai.Message{Role: ai.RoleTool, ToolResults: []ai.ToolResult{{Output: json.RawMessage(`"` + strings.Repeat("z", 27306*3) + `"`)}}}), false},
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
