package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestConversationsMessagesAndDrafts(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	if n, err := b.DeleteChatMessagesAfter(ctx, convA.ID, -1); err != nil || n != 0 {
		t.Errorf("DeleteChatMessagesAfter in a foreign conversation = %d, %v, want nothing deleted", n, err)
	}
	if msgs, _ := a.ChatMessages(ctx, convA.ID); len(msgs) != 1 {
		t.Errorf("the owner lost messages: %+v", msgs)
	}
	if err := b.DeleteConversation(ctx, convA.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteConversation of a foreign conversation = %v, want ErrNotFound", err)
	}
	if _, err := a.Conversation(ctx, convA.ID); err != nil {
		t.Errorf("the owner lost their conversation: %v", err)
	}
}

func TestTitleConversationTitlesOnlyAnUntitledOwnConversation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, _ := mustLibraryItems(t, a, "conn-a", "Alpha")
	untitled, err := a.CreateConversation(ctx, lib.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	titled, err := a.CreateConversation(ctx, lib.ID, "Heists")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		tn   *Tenant
		id   string
		want bool
	}{
		{"foreign", b, untitled.ID, false},
		{"untitled", a, untitled.ID, true},
		{"already titled", a, untitled.ID, false},
		{"titled at creation", a, titled.ID, false},
	}
	for _, tt := range tests {
		if ok, err := tt.tn.TitleConversation(ctx, tt.id, "Silent comedies"); ok != tt.want || err != nil {
			t.Errorf("%s: TitleConversation = %v, %v, want %v", tt.name, ok, err, tt.want)
		}
	}
	for id, want := range map[string]string{untitled.ID: "Silent comedies", titled.ID: "Heists"} {
		if c, _ := a.Conversation(ctx, id); c.Title != want {
			t.Errorf("title = %q, want %q", c.Title, want)
		}
	}
}

func TestStartChatTurnAllowsOneAIRequestPerUser(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, _ := mustLibraryItems(t, tn, "conn-a", "Alpha")
	first, _ := tn.CreateConversation(ctx, lib.ID, "")
	second, _ := tn.CreateConversation(ctx, lib.ID, "")

	msg, run, err := tn.StartChatTurn(ctx, first.ID, "Heist films?", ChatPick{}, "chat.turn")
	if err != nil || msg.Role != "user" || msg.Text != "Heist films?" || run.Type != "chat.turn" ||
		string(run.Payload) != first.ID || run.Status != "queued" {
		t.Fatalf("StartChatTurn = %+v, %+v, %v", msg, run, err)
	}
	// While that turn is queued, no other conversation of the user starts one,
	// and the refused message is not saved.
	if _, busy, err := tn.StartChatTurn(ctx, second.ID, "And capers?", ChatPick{}, "chat.turn"); !errors.Is(err, ErrBusy) || busy.ID != run.ID {
		t.Fatalf("second StartChatTurn = %+v, %v, want ErrBusy with the running job", busy, err)
	}
	if msgs, _ := tn.ChatMessages(ctx, second.ID); len(msgs) != 0 {
		t.Errorf("refused turn saved %d messages", len(msgs))
	}
	// Another user is not held up.
	_, other := mustUser(t, s, "plex-b", RoleMember)
	otherLib, _ := mustLibraryItems(t, other, "conn-b", "Beta")
	theirs, _ := other.CreateConversation(ctx, otherLib.ID, "")
	if _, _, err := other.StartChatTurn(ctx, theirs.ID, "Hi", ChatPick{}, "chat.turn"); err != nil {
		t.Errorf("another user's StartChatTurn = %v", err)
	}
	// A foreign conversation is not found, and queues nothing.
	if _, _, err := other.StartChatTurn(ctx, first.ID, "Hi", ChatPick{}, "other.type"); !errors.Is(err, ErrNotFound) {
		t.Errorf("StartChatTurn on a foreign conversation = %v, want ErrNotFound", err)
	}
	if _, err := other.ActiveJobRun(ctx, "other.type", []byte(first.ID)); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign StartChatTurn queued a job: %v", err)
	}
}

func TestChatAliases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, _ := mustLibraryItems(t, tn, "conn-a", "Alpha")
	c, _ := tn.CreateConversation(ctx, lib.ID, "")

	if ids, err := tn.ChatAliases(ctx, c.ID); err != nil || len(ids) != 0 {
		t.Fatalf("new ChatAliases = %v, %v", ids, err)
	}
	if err := tn.SaveChatAliases(ctx, c.ID, []string{"item-2", "item-1"}); err != nil {
		t.Fatal(err)
	}
	if ids, err := tn.ChatAliases(ctx, c.ID); err != nil || len(ids) != 2 || ids[0] != "item-2" || ids[1] != "item-1" {
		t.Errorf("ChatAliases = %v, %v", ids, err)
	}
	_, other := mustUser(t, s, "plex-b", RoleMember)
	if err := other.SaveChatAliases(ctx, c.ID, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign SaveChatAliases = %v, want ErrNotFound", err)
	}
	if _, err := other.ChatAliases(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign ChatAliases = %v, want ErrNotFound", err)
	}
}

func TestConversationsOnConnectionsSpanLibraries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	movies, _ := mustLibraryItems(t, a, "conn-a", "Alpha")
	other := mustConnection(t, a, "conn-o")
	anime, err := a.SaveLibrary(ctx, other.ID, "2", "Anime", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	inMovies, err := a.CreateConversation(ctx, movies.ID, "Heists")
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	inAnime, err := a.CreateConversation(ctx, anime.ID, "Ghibli")
	if err != nil {
		t.Fatal(err)
	}

	both := []string{movies.ConnectionID, anime.ConnectionID}
	list, err := a.ConversationsOnConnections(ctx, both, 0, 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("ConversationsOnConnections = %+v, %v, want both", list, err)
	}
	if list[0].ID != inAnime.ID || list[0].LibraryID != anime.ID || list[0].LibraryTitle != "Anime" ||
		list[1].ID != inMovies.ID || list[1].LibraryTitle != "Movies" {
		t.Errorf("ConversationsOnConnections = %+v, want Ghibli in Anime then Heists in Movies", list)
	}
	if page, _ := a.ConversationsOnConnections(ctx, both, 1, 1); len(page) != 1 || page[0].ID != inMovies.ID {
		t.Errorf("ConversationsOnConnections offset 1 limit 1 = %+v", page)
	}
	if only, _ := a.ConversationsOnConnections(ctx, []string{movies.ConnectionID}, 0, 10); len(only) != 1 || only[0].ID != inMovies.ID {
		t.Errorf("ConversationsOnConnections on one connection = %+v, want only Heists", only)
	}
	if none, err := a.ConversationsOnConnections(ctx, nil, 0, 10); err != nil || len(none) != 0 {
		t.Errorf("ConversationsOnConnections with no connections = %+v, %v, want none", none, err)
	}
	if foreign, _ := b.ConversationsOnConnections(ctx, both, 0, 10); len(foreign) != 0 {
		t.Errorf("ConversationsOnConnections of another user = %+v, want none", foreign)
	}
}

func TestDeleteChatMessagesAfterDropsLaterMessagesAndTheirDrafts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	lib, _ := mustLibraryItems(t, tn, "conn-a", "Alpha")
	conv, err := tn.CreateConversation(ctx, lib.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, role := range []string{"user", "assistant", "user", "assistant", "tool"} {
		m, err := tn.AppendChatMessage(ctx, NewChatMessage{ConversationID: conv.ID, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	for _, id := range []string{ids[1], ids[3]} {
		if _, err := tn.SaveChatDraft(ctx, conv.ID, id, json.RawMessage(`{}`)); err != nil {
			t.Fatal(err)
		}
	}

	if n, err := tn.DeleteChatMessagesAfter(ctx, conv.ID, 2); err != nil || n != 2 {
		t.Fatalf("DeleteChatMessagesAfter = %d, %v, want 2", n, err)
	}
	msgs, _ := tn.ChatMessages(ctx, conv.ID)
	if len(msgs) != 3 || msgs[2].ID != ids[2] {
		t.Errorf("messages = %+v, want the first three", msgs)
	}
	if drafts, _ := tn.ChatDrafts(ctx, conv.ID); len(drafts) != 1 || drafts[0].MessageID != ids[1] {
		t.Errorf("drafts = %+v, want only the earlier message's", drafts)
	}
	// The next message takes the freed position.
	if m, err := tn.AppendChatMessage(ctx, NewChatMessage{ConversationID: conv.ID, Role: "assistant"}); err != nil || m.Position != 3 {
		t.Errorf("AppendChatMessage = %+v, %v, want position 3", m, err)
	}
}

func TestSeededConversationTakesOnlyAnItemOfItsLibrary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, items := mustLibraryItems(t, a, "conn-a", "Alpha", "Beta")
	_, otherItems := mustLibraryItems(t, a, "conn-a2", "Gamma")
	libB, _ := mustLibraryItems(t, b, "conn-b", "Delta")

	c, err := a.CreateSeededConversation(ctx, lib.ID, "", ConversationSeed{ItemID: items[1]})
	if err != nil || c.SeedItemID != items[1] {
		t.Fatalf("CreateSeededConversation = %+v, %v", c, err)
	}
	if got, err := a.Conversation(ctx, c.ID); err != nil || got.SeedItemID != items[1] {
		t.Errorf("Conversation = %+v, %v, want the seed", got, err)
	}
	if plain, err := a.CreateConversation(ctx, lib.ID, ""); err != nil || plain.SeedItemID != "" {
		t.Errorf("CreateConversation = %+v, %v, want no seed", plain, err)
	}
	for _, tt := range []struct {
		name       string
		tn         *Tenant
		lib, input string
	}{
		{"an item of another library", a, lib.ID, otherItems[0]},
		{"an unknown item", a, lib.ID, "no-such-item"},
		{"another user's item", b, libB.ID, items[0]},
	} {
		if _, err := tt.tn.CreateSeededConversation(ctx, tt.lib, "", ConversationSeed{ItemID: tt.input}); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", tt.name, err)
		}
	}
}

func TestSeededConversationTakesOnlyAnOutputOfItsLibrary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib, _ := mustLibraryItems(t, a, "conn-a", "Alpha")
	other, _ := mustLibraryItems(t, a, "conn-a2", "Gamma")
	libB, _ := mustLibraryItems(t, b, "conn-b", "Delta")
	adopt := func(tn *Tenant, libraryID, key string) ManagedOutput {
		t.Helper()
		o, err := tn.AdoptOutput(ctx, Adoption{LibraryID: libraryID, Kind: "collection", RatingKey: key, Title: "C" + key})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	col, elsewhere, gone, theirs := adopt(a, lib.ID, "70"), adopt(a, other.ID, "71"), adopt(a, lib.ID, "72"), adopt(b, libB.ID, "73")
	if err := a.MarkOutputDeleted(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}

	c, err := a.CreateSeededConversation(ctx, lib.ID, "", ConversationSeed{OutputID: col.ID})
	if err != nil || c.SeedOutputID != col.ID || c.SeedItemID != "" {
		t.Fatalf("CreateSeededConversation = %+v, %v", c, err)
	}
	if got, err := a.Conversation(ctx, c.ID); err != nil || got.SeedOutputID != col.ID {
		t.Errorf("Conversation = %+v, %v, want the seed output", got, err)
	}
	for _, tt := range []struct {
		name   string
		output string
	}{
		{"an output of another library", elsewhere.ID},
		{"a deleted output", gone.ID},
		{"another user's output", theirs.ID},
		{"an unknown output", "no-such-output"},
	} {
		if _, err := a.CreateSeededConversation(ctx, lib.ID, "", ConversationSeed{OutputID: tt.output}); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", tt.name, err)
		}
	}
}
