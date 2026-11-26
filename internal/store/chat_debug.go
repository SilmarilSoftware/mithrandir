package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// ChatTurnDebug is what one chat turn sent to the model. MessageID is the
// user message the turn answered; Debug is the JSON object internal/chat
// recorded.
type ChatTurnDebug struct {
	MessageID, ConversationID string
	Debug                     json.RawMessage
	CreatedAt                 time.Time
}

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

// ChatTurnDebug returns the debug of one of the admin's own chat turns, by
// the user message it answered.
func (a *Admin) ChatTurnDebug(ctx context.Context, messageID string) (ChatTurnDebug, error) {
	row, err := a.t.s.q.AdminGetChatTurnDebug(ctx, db.AdminGetChatTurnDebugParams{MessageID: messageID, AdminID: a.t.userID})
	if err != nil {
		return ChatTurnDebug{}, notFound("chat turn debug", err)
	}
	return ChatTurnDebug{
		MessageID: row.MessageID, ConversationID: row.ConversationID,
		Debug: json.RawMessage(row.Debug), CreatedAt: fromMillis(row.CreatedAt),
	}, nil
}
