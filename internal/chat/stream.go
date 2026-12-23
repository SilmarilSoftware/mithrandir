package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
)

// The longest title and tool summary, in runes, and the most words in a
// title.
const (
	maxTitleRunes   = 60
	maxTitleWords   = 8
	fallbackWords   = 6
	maxSummaryRunes = 100
	// maxTitlePrompt is how much of the first message the title call reads.
	maxTitlePrompt = 500
)

const titlePrompt = "Write a title of at most six words for a conversation that starts with the message below. " +
	"Answer with the title only.\n\nMessage: "

// Title names a conversation from its first message. It asks model, if
// there is one, for a short title and falls back to the message's first
// words when the call fails or answers with nothing usable.
func Title(ctx context.Context, model ai.Model, first string) string {
	if model != nil {
		// The turn ends only once it has a title, and a small model on a CPU
		// can think about one for longer than it took to answer.
		resp, err := model.Chat(ctx, ai.Request{
			Messages:   []ai.Message{{Role: ai.RoleUser, Text: titlePrompt + clip(first, maxTitlePrompt)}},
			NoThinking: true,
		})
		if err == nil {
			if t := cleanTitle(resp.Text); t != "" {
				return t
			}
		}
	}
	return fallbackTitle(first)
}

// cleanTitle keeps the first line of a model's answer without a "Title:"
// label, quotes or a closing full stop, cut to a title's length.
func cleanTitle(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	line = strings.TrimSpace(line)
	if label, rest, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(label), "title") {
		line = rest
	}
	line = strings.TrimFunc(line, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("\"'`*#.", r) })
	return words(line, maxTitleWords)
}

// fallbackTitle is the first words of the message.
func fallbackTitle(first string) string {
	return strings.TrimRight(words(first, fallbackWords), ",;:-")
}

// words returns the first n words of s, single spaced and at most
// maxTitleRunes long.
func words(s string, n int) string {
	f := strings.Fields(s)
	f = f[:min(n, len(f))]
	for len(f) > 1 && utf8.RuneCountInString(strings.Join(f, " ")) > maxTitleRunes {
		f = f[:len(f)-1]
	}
	return clip(strings.Join(f, " "), maxTitleRunes)
}

// clip cuts s to at most n runes.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// inputSummary describes a tool call's arguments in short, for the event
// stream: "key: value" pairs in key order.
func inputSummary(raw json.RawMessage) string {
	var args map[string]json.RawMessage
	if json.Unmarshal(raw, &args) != nil {
		return ""
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(args)) {
		v := string(args[k])
		var s string
		if json.Unmarshal(args[k], &s) == nil {
			v = s
		}
		parts = append(parts, k+": "+v)
	}
	return clip(strings.Join(parts, ", "), maxSummaryRunes)
}

// resultSummary describes a tool result in short, for the event stream. It
// counts item cards and never repeats them.
func resultSummary(out json.RawMessage) string {
	var r struct {
		Error   string  `json:"error"`
		Total   *int64  `json:"total"`
		Cards   *string `json:"cards"`
		Drafted bool    `json:"drafted"`
		Items   int     `json:"items"`
		Asked   bool    `json:"asked"`
	}
	if json.Unmarshal(out, &r) != nil {
		return "done"
	}
	switch {
	case r.Error != "":
		return clip("error: "+r.Error, maxSummaryRunes)
	case r.Drafted:
		return fmt.Sprintf("drafted %d items", r.Items)
	case r.Asked:
		return "asked the user"
	case r.Cards != nil:
		n := 0
		for line := range strings.SplitSeq(*r.Cards, "\n") {
			if strings.TrimSpace(line) != "" {
				n++
			}
		}
		if r.Total != nil && *r.Total > int64(n) {
			return fmt.Sprintf("%d of %d items", n, *r.Total)
		}
		return fmt.Sprintf("%d items", n)
	}
	return "done"
}
