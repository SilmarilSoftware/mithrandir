package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestChatTurnDebugKeepsTheLastTurnsOfItsOwner(t *testing.T) {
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
		m, err := admin.AppendChatMessage(ctx, NewChatMessage{ConversationID: conv.ID, Role: "user", Text: "hi"})
		if err != nil {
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
	if _, err := a.ChatTurnDebug(ctx, turns[0]); !errors.Is(err, ErrNotFound) {
		t.Errorf("the oldest of three turns, keeping two = %v, want ErrNotFound", err)
	}
	got, err := a.ChatTurnDebug(ctx, turns[2])
	if err != nil || got.ConversationID != conv.ID || string(got.Debug) != `{"round":2}` || !got.CreatedAt.Equal(*now) {
		t.Fatalf("ChatTurnDebug = %+v, %v", got, err)
	}

	// Another admin does not see this admin's turns, and nobody can save a
	// debug for a message that is not theirs.
	b, err := other.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.ChatTurnDebug(ctx, turns[2]); !errors.Is(err, ErrNotFound) {
		t.Errorf("another admin's ChatTurnDebug = %v, want ErrNotFound", err)
	}
	if err := other.SaveChatTurnDebug(ctx, conv.ID, turns[2], json.RawMessage(`{}`), 2); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveChatTurnDebug of a foreign message = %v, want ErrNotFound", err)
	}
}
