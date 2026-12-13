package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// SaveChatTurnDebug records the debug of the turn that answered one of the
// conversation's user messages, then keeps only the user's keep most recent
// turns. debug must be a JSON object.
func (t *Tenant) SaveChatTurnDebug(ctx context.Context, conversationID, messageID string, debug json.RawMessage, keep int) error {
	return t.s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		n, err := q.SaveChatTurnDebug(ctx, db.SaveChatTurnDebugParams{
			Debug: string(debug), Now: t.s.nowMillis(),
			MessageID: messageID, ConversationID: conversationID, UserID: t.userID,
		})
		if err := rowsOrNotFound("save chat turn debug", n, err); err != nil {
			return err
		}
		return q.PruneChatTurnDebug(ctx, db.PruneChatTurnDebugParams{UserID: t.userID, Keep: int64(keep)})
	})
}

// ChatDebugEnabled reports whether the admin turned Debug on for their own
// chats. It is off until they do.
func (a *Admin) ChatDebugEnabled(ctx context.Context) (bool, error) {
	rows, err := a.t.s.q.AdminGetChatDebugEnabled(ctx, a.t.userID)
	if err != nil {
		return false, fmt.Errorf("chat debug setting: %w", err)
	}
	return len(rows) == 1 && rows[0] == 1, nil
}

// SetChatDebugEnabled turns Debug on or off for the admin's own chats.
func (a *Admin) SetChatDebugEnabled(ctx context.Context, enabled bool) error {
	var on int64
	if enabled {
		on = 1
	}
	n, err := a.t.s.q.AdminSetChatDebugEnabled(ctx, db.AdminSetChatDebugEnabledParams{Enabled: on, Now: a.t.s.nowMillis(), AdminID: a.t.userID})
	return rowsOrNotFound("set chat debug setting", n, err)
}

// ChatTurnRecord is one user message of a conversation and, when it is
// still kept, the debug of the turn that answered it.
type ChatTurnRecord struct {
	// Title is the conversation's title.
	MessageID, ConversationID, Title, Text string
	// Debug is the JSON object internal/chat recorded, or nil when the turn's
	// debug was pruned or never saved.
	Debug json.RawMessage
}

// ChatDebugTurns returns the user messages of the admin's conversation up
// to and including messageID, oldest first, with their turns' debug. It
// returns ErrNotFound unless messageID is one of the admin's own user
// messages.
func (a *Admin) ChatDebugTurns(ctx context.Context, messageID string) ([]ChatTurnRecord, error) {
	rows, err := a.t.s.q.AdminChatDebugTurns(ctx, db.AdminChatDebugTurnsParams{MessageID: messageID, AdminID: a.t.userID})
	if err != nil {
		return nil, fmt.Errorf("chat debug turns: %w", err)
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	out := make([]ChatTurnRecord, 0, len(rows))
	for _, r := range rows {
		rec := ChatTurnRecord{MessageID: r.ID, ConversationID: r.ConversationID, Title: r.Title, Text: r.Text}
		if r.Debug.Valid {
			rec.Debug = json.RawMessage(r.Debug.String)
		}
		out = append(out, rec)
	}
	return out, nil
}

// ChatDebugSnapshot is a saved copy of what a conversation's turns sent to
// the model. Snapshot is the JSON object internal/chat built; a list leaves
// it nil.
type ChatDebugSnapshot struct {
	ID, ConversationID, MessageID, Title string
	Turns                                int
	Snapshot                             json.RawMessage
	CreatedAt                            time.Time
}

// SaveChatDebugSnapshot stores a snapshot under a new ID and returns it.
// Snapshot must be a JSON object and Turns at least one.
func (a *Admin) SaveChatDebugSnapshot(ctx context.Context, s ChatDebugSnapshot) (ChatDebugSnapshot, error) {
	s.ID, s.CreatedAt = a.t.s.newID(), fromMillis(a.t.s.nowMillis())
	n, err := a.t.s.q.AdminInsertChatDebugSnapshot(ctx, db.AdminInsertChatDebugSnapshotParams{
		ID: s.ID, ConversationID: s.ConversationID, MessageID: s.MessageID, Title: s.Title,
		Turns: int64(s.Turns), Snapshot: string(s.Snapshot), Now: s.CreatedAt.UnixMilli(), AdminID: a.t.userID,
	})
	if err := rowsOrNotFound("save chat debug snapshot", n, err); err != nil {
		return ChatDebugSnapshot{}, err
	}
	return s, nil
}

// ChatDebugSnapshots lists the admin's snapshots, newest first, without
// their contents.
func (a *Admin) ChatDebugSnapshots(ctx context.Context) ([]ChatDebugSnapshot, error) {
	rows, err := a.t.s.q.AdminListChatDebugSnapshots(ctx, a.t.userID)
	if err != nil {
		return nil, fmt.Errorf("list chat debug snapshots: %w", err)
	}
	out := make([]ChatDebugSnapshot, 0, len(rows))
	for _, r := range rows {
		out = append(out, ChatDebugSnapshot{ID: r.ID, ConversationID: r.ConversationID, MessageID: r.MessageID,
			Title: r.Title, Turns: int(r.Turns), CreatedAt: fromMillis(r.CreatedAt)})
	}
	return out, nil
}

// ChatDebugSnapshot returns one of the admin's snapshots with its contents.
func (a *Admin) ChatDebugSnapshot(ctx context.Context, id string) (ChatDebugSnapshot, error) {
	r, err := a.t.s.q.AdminGetChatDebugSnapshot(ctx, db.AdminGetChatDebugSnapshotParams{ID: id, AdminID: a.t.userID})
	if err != nil {
		return ChatDebugSnapshot{}, notFound("chat debug snapshot", err)
	}
	return ChatDebugSnapshot{ID: r.ID, ConversationID: r.ConversationID, MessageID: r.MessageID, Title: r.Title,
		Turns: int(r.Turns), Snapshot: json.RawMessage(r.Snapshot), CreatedAt: fromMillis(r.CreatedAt)}, nil
}

// DeleteChatDebugSnapshot deletes one of the admin's snapshots.
func (a *Admin) DeleteChatDebugSnapshot(ctx context.Context, id string) error {
	n, err := a.t.s.q.AdminDeleteChatDebugSnapshot(ctx, db.AdminDeleteChatDebugSnapshotParams{ID: id, AdminID: a.t.userID})
	return rowsOrNotFound("delete chat debug snapshot", n, err)
}

// DeleteChatDebugSnapshots deletes every snapshot of the admin's and returns
// how many there were.
func (a *Admin) DeleteChatDebugSnapshots(ctx context.Context) (int, error) {
	n, err := a.t.s.q.AdminDeleteChatDebugSnapshots(ctx, a.t.userID)
	if err != nil {
		return 0, fmt.Errorf("delete chat debug snapshots: %w", err)
	}
	return int(n), nil
}
