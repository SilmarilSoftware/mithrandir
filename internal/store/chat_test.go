package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestConversationsMessagesAndDrafts(t *testing.T) {
	ctx := context.Background()
	s, now := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, _ := mustLibraryItems(t, tn, "conn-a", "Alpha")

	first, err := tn.CreateConversation(ctx, lib.ID, "Heists")
	if err != nil || first.LibraryID != lib.ID || first.Title != "Heists" || !first.CreatedAt.Equal(t0) {
		t.Fatalf("CreateConversation = %+v, %v", first, err)
	}
	*now = now.Add(time.Minute)
	second, err := tn.CreateConversation(ctx, lib.ID, "")
	if err != nil {
		t.Fatal(err)
	}

	// A message moves its conversation to the top of the list.
	*now = now.Add(time.Minute)
	call := ToolCall{ID: "call-1", Name: "filter_library", Input: json.RawMessage(`{"genre":"Crime"}`)}
	asked, err := tn.AppendChatMessage(ctx, NewChatMessage{ConversationID: first.ID, Role: "user", Text: "Heist films?"})
	if err != nil || asked.Position != 0 || len(asked.ToolCalls) != 0 {
		t.Fatalf("AppendChatMessage = %+v, %v", asked, err)
	}
	called, err := tn.AppendChatMessage(ctx, NewChatMessage{
		ConversationID: first.ID, Role: "assistant", ToolCalls: []ToolCall{call}, InputTokens: 120, OutputTokens: 15,
	})
	if err != nil || called.Position != 1 {
		t.Fatalf("AppendChatMessage = %+v, %v", called, err)
	}
	result := ToolResult{CallID: "call-1", Name: "filter_library", Output: json.RawMessage(`{"items":[]}`)}
	if _, err := tn.AppendChatMessage(ctx, NewChatMessage{ConversationID: first.ID, Role: "tool", ToolResults: []ToolResult{result}}); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.AppendChatMessage(ctx, NewChatMessage{ConversationID: first.ID, Role: "system"}); err == nil {
		t.Error("AppendChatMessage with an unknown role succeeded")
	}
	list, err := tn.Conversations(ctx, lib.ID, 0, 10)
	if err != nil || len(list) != 2 || list[0].ID != first.ID || list[1].ID != second.ID || !list[0].UpdatedAt.Equal(*now) {
		t.Fatalf("Conversations = %+v, %v, want the updated one first", list, err)
	}
	if page, _ := tn.Conversations(ctx, lib.ID, 1, 1); len(page) != 1 || page[0].ID != second.ID {
		t.Errorf("Conversations offset 1 limit 1 = %+v", page)
	}

	msgs, err := tn.ChatMessages(ctx, first.ID)
	if err != nil || len(msgs) != 3 {
		t.Fatalf("ChatMessages = %+v, %v", msgs, err)
	}
	if m := msgs[1]; m.Role != "assistant" || len(m.ToolCalls) != 1 || m.ToolCalls[0].Name != "filter_library" ||
		string(m.ToolCalls[0].Input) != `{"genre":"Crime"}` || m.InputTokens != 120 || m.OutputTokens != 15 {
		t.Errorf("assistant message = %+v", m)
	}
	if m := msgs[2]; m.Role != "tool" || len(m.ToolResults) != 1 || m.ToolResults[0].CallID != "call-1" ||
		string(m.ToolResults[0].Output) != `{"items":[]}` {
		t.Errorf("tool message = %+v", m)
	}

	draft, err := tn.SaveChatDraft(ctx, first.ID, called.ID, json.RawMessage(`{"title":"Heists"}`))
	if err != nil || draft.ProposalID != "" {
		t.Fatalf("SaveChatDraft = %+v, %v", draft, err)
	}
	if _, err := tn.SaveChatDraft(ctx, second.ID, called.ID, json.RawMessage(`{}`)); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveChatDraft for another conversation's message = %v, want ErrNotFound", err)
	}
	if _, err := tn.SaveChatDraft(ctx, first.ID, called.ID, json.RawMessage(`[1]`)); err == nil {
		t.Error("SaveChatDraft with a non-object draft succeeded")
	}
	drafts, err := tn.ChatDrafts(ctx, first.ID)
	if err != nil || len(drafts) != 1 || drafts[0].ID != draft.ID || drafts[0].MessageID != called.ID ||
		string(drafts[0].Draft) != `{"title":"Heists"}` {
		t.Fatalf("ChatDrafts = %+v, %v", drafts, err)
	}

	if err := tn.DeleteConversation(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tn.Conversation(ctx, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Conversation after delete = %v, want ErrNotFound", err)
	}
	if msgs, _ := tn.ChatMessages(ctx, first.ID); len(msgs) != 0 {
		t.Errorf("messages outlived their conversation: %+v", msgs)
	}
	if drafts, _ := tn.ChatDrafts(ctx, first.ID); len(drafts) != 0 {
		t.Errorf("drafts outlived their conversation: %+v", drafts)
	}
	if err := tn.DeleteConversation(ctx, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second DeleteConversation = %v, want ErrNotFound", err)
	}
}

func TestConversationsAreScopedToTheirOwner(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	libA, _ := mustLibraryItems(t, a, "conn-a", "Alpha")
	libB, _ := mustLibraryItems(t, b, "conn-b", "Beta")
	convA, err := a.CreateConversation(ctx, libA.ID, "A")
	if err != nil {
		t.Fatal(err)
	}
	msgA, err := a.AppendChatMessage(ctx, NewChatMessage{ConversationID: convA.ID, Role: "user", Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveChatDraft(ctx, convA.ID, msgA.ID, json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	convB, err := b.CreateConversation(ctx, libB.ID, "B")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := b.CreateConversation(ctx, libA.ID, "X"); !errors.Is(err, ErrNotFound) {
		t.Errorf("CreateConversation in a foreign library = %v, want ErrNotFound", err)
	}
	if _, err := b.Conversation(ctx, convA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Conversation of a foreign conversation = %v, want ErrNotFound", err)
	}
	if list, _ := b.Conversations(ctx, libA.ID, 0, 10); len(list) != 0 {
		t.Errorf("Conversations of a foreign library = %+v, want none", list)
	}
	if _, err := b.AppendChatMessage(ctx, NewChatMessage{ConversationID: convA.ID, Role: "user"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("AppendChatMessage to a foreign conversation = %v, want ErrNotFound", err)
	}
	if msgs, _ := b.ChatMessages(ctx, convA.ID); len(msgs) != 0 {
		t.Errorf("ChatMessages of a foreign conversation = %+v, want none", msgs)
	}
	if _, err := b.SaveChatDraft(ctx, convA.ID, msgA.ID, json.RawMessage(`{}`)); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveChatDraft in a foreign conversation = %v, want ErrNotFound", err)
	}
	if _, err := b.SaveChatDraft(ctx, convB.ID, msgA.ID, json.RawMessage(`{}`)); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveChatDraft on a foreign message = %v, want ErrNotFound", err)
	}
	if drafts, _ := b.ChatDrafts(ctx, convA.ID); len(drafts) != 0 {
		t.Errorf("ChatDrafts of a foreign conversation = %+v, want none", drafts)
	}
	if err := b.DeleteConversation(ctx, convA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteConversation of a foreign conversation = %v, want ErrNotFound", err)
	}
	if _, err := a.Conversation(ctx, convA.ID); err != nil {
		t.Errorf("the owner lost their conversation: %v", err)
	}
}
