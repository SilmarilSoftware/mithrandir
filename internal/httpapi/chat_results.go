package httpapi

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

const (
	previewItems    = 6
	previewMessages = 50
)

// resultAliases reads only the leading alias of each "3 | Alien (1979) | ..."
// card returned by library tools. Keep a few spares for items that have gone
// away since the search. Never infer an item from the assistant's prose.
func resultAliases(results []store.ToolResult) []int {
	var aliases []int
	for _, result := range results {
		switch result.Name {
		case "search_library", "filter_library", "similar_items", "inspect_items":
		default:
			continue
		}
		var out struct{ Cards, Error string }
		if json.Unmarshal(result.Output, &out) != nil || out.Error != "" {
			continue
		}
		for line := range strings.SplitSeq(out.Cards, "\n") {
			prefix, title, ok := strings.Cut(line, " | ")
			n, err := strconv.Atoi(prefix)
			if !ok || strings.TrimSpace(title) == "" || err != nil || n < 1 ||
				strconv.Itoa(n) != prefix || slices.Contains(aliases, n) {
				continue
			}
			aliases = append(aliases, n)
			if len(aliases) == 2*previewItems {
				return aliases
			}
		}
	}
	return aliases
}

// recentResultCards bounds the live item lookup to 50 messages × 12 cards,
// starting at the newest tool results even in a long conversation.
func recentResultCards(messages []chatMessageJSON) map[int][]int {
	cards := make(map[int][]int)
	for i, m := range slices.Backward(messages) {
		if m.Role != "tool" {
			continue
		}
		if ns := resultAliases(m.ToolResults); len(ns) > 0 {
			cards[i] = ns
		}
		if len(cards) == previewMessages {
			break
		}
	}
	return cards
}

// addChatResults resolves the most recent result sets in two reads at most.
// Aliases belong to the conversation. Only a live item in its own library
// supplies a poster ID, title and year, even for old or stale tool results.
func addChatResults(ctx context.Context, tn *store.Tenant, c store.Conversation, messages []chatMessageJSON) error {
	cards := recentResultCards(messages)
	if len(cards) == 0 {
		return nil
	}
	aliases, err := tn.ChatAliases(ctx, c.ID)
	if err != nil {
		return err
	}
	var ids []string
	for _, ns := range cards {
		for _, n := range ns {
			if n <= len(aliases) {
				ids = append(ids, aliases[n-1])
			}
		}
	}
	items, err := tn.LiveItems(ctx, c.LibraryID, ids)
	if err != nil {
		return err
	}
	live := make(map[string]itemSummary, len(items))
	for _, it := range items {
		live[it.ID] = itemSummary{ID: it.ID, Title: it.Title, Year: it.Year}
	}
	for i, ns := range cards {
		for _, n := range ns {
			if n > len(aliases) {
				continue
			}
			if item, ok := live[aliases[n-1]]; ok {
				messages[i].Results = append(messages[i].Results, item)
				if len(messages[i].Results) == previewItems {
					break
				}
			}
		}
	}
	return nil
}
