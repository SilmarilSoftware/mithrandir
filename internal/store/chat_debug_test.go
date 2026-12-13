package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestChatDebugTurnsKeepTheLastTurnsOfTheirOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, admin := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleAdmin)
	lib, _ := mustLibraryItems(t, admin, "conn-a", "Alpha")
	conv, err := admin.CreateConversation(ctx, lib.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	var turns []string
	for i := range 3 {
		*now = now.Add(time.Minute)
		m, err := admin.AppendChatMessage(ctx, NewChatMessage{ConversationID: conv.ID, Role: "user", Text: fmt.Sprintf("ask %d", i)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := admin.AppendChatMessage(ctx, NewChatMessage{ConversationID: conv.ID, Role: "assistant", Text: "answer"}); err != nil {
			t.Fatal(err)
		}
		debug := json.RawMessage(fmt.Sprintf(`{"round":%d}`, i))
		if err := admin.SaveChatTurnDebug(ctx, conv.ID, m.ID, debug, 2); err != nil {
			t.Fatalf("SaveChatTurnDebug %d: %v", i, err)
		}
		turns = append(turns, m.ID)
	}

	a, err := admin.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Up to the second turn: the oldest of three, keeping two, has no debug.
	got, err := a.ChatDebugTurns(ctx, turns[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].MessageID != turns[0] || got[0].Text != "ask 0" || got[0].Debug != nil ||
		got[1].MessageID != turns[1] || string(got[1].Debug) != `{"round":1}` || got[1].ConversationID != conv.ID {
		t.Fatalf("ChatDebugTurns = %+v", got)
	}
	if got, err := a.ChatDebugTurns(ctx, turns[2]); err != nil || len(got) != 3 {
		t.Fatalf("ChatDebugTurns of the last turn = %d turns, %v", len(got), err)
	}

	// Another admin does not see this admin's turns, and nobody can save a
	// debug for a message that is not theirs.
	b, err := other.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ChatDebugTurns(ctx, turns[2]); !errors.Is(err, ErrNotFound) {
		t.Errorf("another admin's ChatDebugTurns = %v, want ErrNotFound", err)
	}
	if err := other.SaveChatTurnDebug(ctx, conv.ID, turns[2], json.RawMessage(`{}`), 2); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveChatTurnDebug of a foreign message = %v, want ErrNotFound", err)
	}
}

func TestChatDebugSettingIsOffUntilTheAdminTurnsItOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, admin := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleAdmin)
	a, b := mustAdmin(t, admin), mustAdmin(t, other)
	for _, step := range []bool{true, false, true} {
		if err := a.SetChatDebugEnabled(ctx, step); err != nil {
			t.Fatal(err)
		}
		if on, err := a.ChatDebugEnabled(ctx); err != nil || on != step {
			t.Fatalf("after setting %v, ChatDebugEnabled = %v, %v", step, on, err)
		}
	}
	if on, err := b.ChatDebugEnabled(ctx); err != nil || on {
		t.Errorf("another admin's setting = %v, %v, want off", on, err)
	}
}

func TestChatDebugSnapshotsBelongToTheirOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, admin := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleAdmin)
	a, b := mustAdmin(t, admin), mustAdmin(t, other)
	lib, _ := mustLibraryItems(t, admin, "conn-a", "Alpha")
	conv, err := admin.CreateConversation(ctx, lib.ID, "")
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	for i := range 3 {
		*now = now.Add(time.Minute)
		saved, err := a.SaveChatDebugSnapshot(ctx, ChatDebugSnapshot{ConversationID: conv.ID, MessageID: "m",
			Title: fmt.Sprintf("Chat %d", i), Turns: i + 1, Snapshot: json.RawMessage(`{"turns":[]}`)})
		if err != nil {
			t.Fatal(err)
		}
		if saved.ID == "" || !saved.CreatedAt.Equal(*now) {
			t.Fatalf("saved = %+v", saved)
		}
		ids = append(ids, saved.ID)
	}
	list, err := a.ChatDebugSnapshots(ctx)
	if err != nil || len(list) != 3 || list[0].ID != ids[2] || list[0].Title != "Chat 2" || list[0].Turns != 3 || list[0].Snapshot != nil {
		t.Fatalf("ChatDebugSnapshots = %+v, %v, want newest first without contents", list, err)
	}

	// A snapshot is a copy: it outlives its chat.
	if err := admin.DeleteConversation(ctx, conv.ID); err != nil {
		t.Fatal(err)
	}
	got, err := a.ChatDebugSnapshot(ctx, ids[0])
	if err != nil || string(got.Snapshot) != `{"turns":[]}` || got.ConversationID != conv.ID {
		t.Fatalf("ChatDebugSnapshot = %+v, %v", got, err)
	}

	// Another admin can neither read nor delete it, nor sees it listed.
	if _, err := b.ChatDebugSnapshot(ctx, ids[0]); !errors.Is(err, ErrNotFound) {
		t.Errorf("another admin's ChatDebugSnapshot = %v, want ErrNotFound", err)
	}
	if err := b.DeleteChatDebugSnapshot(ctx, ids[0]); !errors.Is(err, ErrNotFound) {
		t.Errorf("another admin's DeleteChatDebugSnapshot = %v, want ErrNotFound", err)
	}
	if n, err := b.DeleteChatDebugSnapshots(ctx); err != nil || n != 0 {
		t.Errorf("another admin's DeleteChatDebugSnapshots = %d, %v, want 0", n, err)
	}
	if list, err := b.ChatDebugSnapshots(ctx); err != nil || len(list) != 0 {
		t.Errorf("another admin's list = %+v, %v", list, err)
	}

	if err := a.DeleteChatDebugSnapshot(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ChatDebugSnapshot(ctx, ids[0]); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted snapshot = %v, want ErrNotFound", err)
	}
	if n, err := a.DeleteChatDebugSnapshots(ctx); err != nil || n != 2 {
		t.Errorf("DeleteChatDebugSnapshots = %d, %v, want the other 2", n, err)
	}
	if list, err := a.ChatDebugSnapshots(ctx); err != nil || len(list) != 0 {
		t.Errorf("list after deleting all = %+v, %v", list, err)
	}
}

func mustAdmin(t *testing.T, tn *Tenant) *Admin {
	t.Helper()
	a, err := tn.Admin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return a
}
