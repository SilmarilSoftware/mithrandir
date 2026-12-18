package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestChatResultPosters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	other := e.newReviewer(t, "plex-b", fakeAccountToken)
	conv, err := r.tn.CreateConversation(ctx, r.libraryID, "")
	if err != nil {
		t.Fatal(err)
	}
	lib, err := r.tn.Library(ctx, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := r.tn.SaveLibrary(ctx, lib.ConnectionID, "9", "Elsewhere", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	outside, err := r.tn.SaveLibraryItems(ctx, elsewhere.ID, "sync", []store.CatalogItem{{RatingKey: "901", Title: "Elsewhere", MediaType: "movie"}})
	if err != nil {
		t.Fatal(err)
	}
	// The first two aliases point outside the conversation's library.
	ids := append([]string{other.items[0], outside[0]}, r.items[:7]...)
	if err := r.tn.SaveChatAliases(ctx, conv.ID, ids); err != nil {
		t.Fatal(err)
	}
	tool := func(name, out string) store.ToolResult {
		return store.ToolResult{Name: name, CallID: name, Output: json.RawMessage(out)}
	}
	appendMessage := func(results ...store.ToolResult) {
		t.Helper()
		if _, err := r.tn.AppendChatMessage(ctx, store.NewChatMessage{
			ConversationID: conv.ID, Role: "tool", ToolResults: results,
		}); err != nil {
			t.Fatal(err)
		}
	}
	appendMessage(
		tool("filter_library", `{"cards":"1 | Other user\n2 | Other library\n4 | Old title\n4 | Repeated"}`),
		tool("search_library", `{"cards":"3 | Next"}`),
	)
	appendMessage(tool("similar_items", `{"cards":"9 | A\n8 | B\n7 | C\n6 | D\n5 | E\n4 | F\n3 | G"}`))
	appendMessage(tool("inspect_items", `{"cards":"5 | Details"}`))
	appendMessage(
		tool("filter_library", `{"cards":"0 | Zero\n-1 | Negative\n+3 | Invalid\n42 | Missing\n6\n4 | "}`),
		tool("search_library", `{"error":"failed","cards":"5 | Ignored"}`),
		tool("similar_items", `{"cards":[]}`),
		tool("other", `{"cards":"3 | Other"}`),
	)
	read := func() []any {
		t.Helper()
		status, body := e.review(t, r.s, "GET", "/api/v1/conversations/"+conv.ID, nil)
		msgs, _ := body["messages"].([]any)
		if status != http.StatusOK || len(msgs) != 4 {
			t.Fatalf("GET conversation = %d %v", status, body)
		}
		return msgs
	}
	messages := read()
	for i, want := range [][]int{{3, 2}, {8, 7, 6, 5, 4, 3}, {4}, {}} {
		m := messages[i].(map[string]any)
		got, _ := m["results"].([]any)
		if len(got) != len(want) {
			t.Fatalf("message %d results = %v, want %d items", i, got, len(want))
		}
		for j, n := range want {
			item, err := r.tn.Item(ctx, r.libraryID, ids[n])
			if err != nil {
				t.Fatal(err)
			}
			if row := got[j].(map[string]any); row["id"] != item.ID || row["title"] != item.Title || row["year"] != float64(item.Year) {
				t.Errorf("message %d result %d = %v, want live item %s", i, j, row, item.Title)
			}
		}
	}
	if _, err := r.tn.FinishLibrarySync(ctx, r.libraryID, "sync-gone", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	for _, m := range read() {
		if _, ok := m.(map[string]any)["results"]; ok {
			t.Errorf("unexpected results after removal: %v", m)
		}
	}
}

// A long conversation must not grow the batch of items read for posters.
func TestRecentResultCards(t *testing.T) {
	t.Parallel()
	cards := "1 | First\n" + strings.Repeat("1 | Repeated\n", 20)
	for i := 2; i <= 30; i++ {
		cards += strconv.Itoa(i) + " | Next\n"
	}
	raw, err := json.Marshal(map[string]string{"cards": cards})
	if err != nil {
		t.Fatal(err)
	}
	results := []store.ToolResult{{Name: "search_library", Output: raw}}
	msgs := make([]chatMessageJSON, previewMessages+1)
	for i := range msgs {
		msgs[i] = chatMessageJSON{Role: "tool", ToolResults: results}
	}
	msgs = append(msgs, chatMessageJSON{Role: "assistant", ToolResults: results})
	got := recentResultCards(msgs)
	if len(got) != previewMessages || got[0] != nil || got[len(msgs)-1] != nil {
		t.Fatalf("want the latest %d tool results, got %v", previewMessages, got)
	}
	for i, ns := range got {
		if len(ns) != 2*previewItems || ns[1] != 2 {
			t.Fatalf("message %d has aliases %v", i, ns)
		}
	}
}
