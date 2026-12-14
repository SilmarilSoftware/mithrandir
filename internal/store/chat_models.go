package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// ErrChatModelOffered means the provider's model is already offered for chat.
var ErrChatModelOffered = errors.New("store: the model is already offered for chat")

// ErrChatModelDefault means the chat model is the default, which stays
// offered until another model is the default.
var ErrChatModelDefault = errors.New("store: the chat model is the default")

// ChatModel is a provider's model an admin offers for chat, with the name
// and note people see when they pick it. Default is true for the one the
// chat role points at, which new chats start on.
type ChatModel struct {
	ID         int64
	ProviderID string
	Model      string
	Name       string
	Note       string
	Default    bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ChatModels lists the offered chat models by name.
func (a *Admin) ChatModels(ctx context.Context) ([]ChatModel, error) {
	rows, err := a.t.s.q.AdminListChatModels(ctx, a.t.userID)
	if err != nil {
		return nil, fmt.Errorf("list chat models: %w", err)
	}
	out := make([]ChatModel, 0, len(rows))
	for _, r := range rows {
		out = append(out, ChatModel{
			ID: r.ID, ProviderID: r.ProviderID, Model: r.Model, Name: r.Name, Note: r.Note, Default: r.IsDefault == 1,
			CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
		})
	}
	return out, nil
}

// ChatModel returns one offered chat model.
func (a *Admin) ChatModel(ctx context.Context, id int64) (ChatModel, error) {
	all, err := a.ChatModels(ctx)
	if err != nil {
		return ChatModel{}, err
	}
	for _, m := range all {
		if m.ID == id {
			return m, nil
		}
	}
	return ChatModel{}, ErrNotFound
}

// AddChatModel offers m's provider and model for chat under m's name and
// note. An unknown provider is ErrNotFound, and a model already offered is
// ErrChatModelOffered.
func (a *Admin) AddChatModel(ctx context.Context, m ChatModel) (ChatModel, error) {
	id, err := a.t.s.q.AdminAddChatModel(ctx, db.AdminAddChatModelParams{
		Model: m.Model, Name: m.Name, Note: m.Note, Now: a.t.s.nowMillis(), ProviderID: m.ProviderID, AdminID: a.t.userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		offered, oerr := a.t.s.q.AdminChatModelOffered(ctx, db.AdminChatModelOfferedParams{ProviderID: m.ProviderID, Model: m.Model, AdminID: a.t.userID})
		if oerr != nil {
			return ChatModel{}, fmt.Errorf("add chat model: %w", oerr)
		}
		if offered {
			return ChatModel{}, ErrChatModelOffered
		}
		return ChatModel{}, ErrNotFound
	}
	if err != nil {
		return ChatModel{}, fmt.Errorf("add chat model: %w", err)
	}
	return a.ChatModel(ctx, id)
}

// UpdateChatModel renames chat model m.ID and replaces its note. Its
// provider and model stay: offer another model to change them.
func (a *Admin) UpdateChatModel(ctx context.Context, m ChatModel) (ChatModel, error) {
	n, err := a.t.s.q.AdminUpdateChatModel(ctx, db.AdminUpdateChatModelParams{
		Name: m.Name, Note: m.Note, Now: a.t.s.nowMillis(), ID: m.ID, AdminID: a.t.userID,
	})
	if err := rowsOrNotFound("update chat model", n, err); err != nil {
		return ChatModel{}, err
	}
	return a.ChatModel(ctx, m.ID)
}

// RemoveChatModel stops offering a chat model. An unknown one is
// ErrNotFound, and the default is ErrChatModelDefault.
func (a *Admin) RemoveChatModel(ctx context.Context, id int64) error {
	n, err := a.t.s.q.AdminRemoveChatModel(ctx, db.AdminRemoveChatModelParams{ID: id, AdminID: a.t.userID})
	if err != nil {
		return fmt.Errorf("remove chat model: %w", err)
	}
	if n > 0 {
		return nil
	}
	if _, err := a.ChatModel(ctx, id); err != nil {
		return err
	}
	return ErrChatModelDefault
}

// MakeChatModelDefault points the chat role at an offered chat model, so new
// chats start on it. An unknown one is ErrNotFound.
func (a *Admin) MakeChatModelDefault(ctx context.Context, id int64) error {
	n, err := a.t.s.q.AdminMakeChatModelDefault(ctx, db.AdminMakeChatModelDefaultParams{Now: a.t.s.nowMillis(), ID: id, AdminID: a.t.userID})
	return rowsOrNotFound("make chat model default", n, err)
}

// ChatPick is an offered chat model as a chat turn uses it: the provider and
// model it calls, and the name people saw when they sent the message.
type ChatPick struct {
	ProviderID, Model, Name string
}

// ChatModelChoice is an offered chat model as a person picks it. Provider
// holds only its name, type and base URL: enough to say where it runs.
type ChatModelChoice struct {
	ID              int64
	Name, Note      string
	Provider        AIProvider
	Default, Picked bool
}

// ChatModelChoices lists the chat models the user can pick, by name.
func (t *Tenant) ChatModelChoices(ctx context.Context) ([]ChatModelChoice, error) {
	rows, err := t.s.q.ListChatModelChoices(ctx, t.userID)
	if err != nil {
		return nil, fmt.Errorf("list chat model choices: %w", err)
	}
	out := make([]ChatModelChoice, 0, len(rows))
	for _, r := range rows {
		out = append(out, ChatModelChoice{
			ID: r.ID, Name: r.Name, Note: r.Note,
			Provider: AIProvider{Name: r.ProviderName, Type: r.ProviderType, BaseURL: r.ProviderBaseUrl},
			Default:  r.IsDefault == 1, Picked: r.IsPicked == 1,
		})
	}
	return out, nil
}

// PickChatModel makes an offered chat model the one the user's next
// messages go to. An unknown one is ErrNotFound.
func (t *Tenant) PickChatModel(ctx context.Context, id int64) error {
	n, err := t.s.q.PickChatModel(ctx, db.PickChatModelParams{Now: t.s.nowMillis(), UserID: t.userID, ID: id})
	return rowsOrNotFound("pick chat model", n, err)
}

// ChatModelPick is the chat model the user's next message goes to: their
// pick, else the default. With neither it is ErrNotFound.
func (t *Tenant) ChatModelPick(ctx context.Context) (ChatPick, error) {
	r, err := t.s.q.GetChatModelForUser(ctx, t.userID)
	if err != nil {
		return ChatPick{}, notFound("chat model pick", err)
	}
	return ChatPick{ProviderID: r.ProviderID, Model: r.Model, Name: r.Name}, nil
}

// OfferedChatProvider returns the provider of a model still offered for
// chat. A provider or model that is not offered is ErrNotFound.
func (s *Store) OfferedChatProvider(ctx context.Context, providerID, model string) (AIProvider, error) {
	r, err := s.q.GetOfferedChatProvider(ctx, db.GetOfferedChatProviderParams{ProviderID: providerID, Model: model})
	if err != nil {
		return AIProvider{}, notFound("offered chat provider", err)
	}
	return aiProviderFromRow(r), nil
}
