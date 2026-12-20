package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// MaxAgentTokens is how many agent tokens one person may hold.
const MaxAgentTokens = 25

// ErrTooManyAgentTokens means the person already holds MaxAgentTokens.
var ErrTooManyAgentTokens = errors.New("store: too many agent tokens")

// AgentToken lets an MCP client act as its user. Only the token's hash is
// stored. LastUsedAt is zero until the first use.
type AgentToken struct {
	ID, UserID, Name      string
	CreatedAt, LastUsedAt time.Time
}

// NewAgentToken is the input to Tenant.CreateAgentToken.
type NewAgentToken struct {
	Name      string
	TokenHash []byte
}

// CreateAgentToken adds an agent token for the user, or returns
// ErrTooManyAgentTokens.
func (t *Tenant) CreateAgentToken(ctx context.Context, nt NewAgentToken) (AgentToken, error) {
	at := AgentToken{ID: t.s.newID(), UserID: t.userID, Name: nt.Name, CreatedAt: fromMillis(t.s.nowMillis())}
	n, err := t.s.q.CreateAgentToken(ctx, db.CreateAgentTokenParams{
		ID: at.ID, Name: at.Name, TokenHash: nt.TokenHash, Now: at.CreatedAt.UnixMilli(), UserID: t.userID, MaxTokens: MaxAgentTokens,
	})
	if err := rowsOrNotFound("create agent token", n, err); err != nil {
		if errors.Is(err, ErrNotFound) {
			if _, uerr := t.User(ctx); uerr == nil {
				return AgentToken{}, ErrTooManyAgentTokens
			}
		}
		return AgentToken{}, err
	}
	return at, nil
}

// AgentTokens lists the user's agent tokens, newest first.
func (t *Tenant) AgentTokens(ctx context.Context) ([]AgentToken, error) {
	rows, err := t.s.q.ListAgentTokens(ctx, t.userID)
	if err != nil {
		return nil, fmt.Errorf("list agent tokens: %w", err)
	}
	out := make([]AgentToken, 0, len(rows))
	for _, r := range rows {
		out = append(out, agentTokenFromRow(r))
	}
	return out, nil
}

// DeleteAgentToken revokes one of the user's agent tokens.
func (t *Tenant) DeleteAgentToken(ctx context.Context, id string) error {
	n, err := t.s.q.DeleteAgentToken(ctx, db.DeleteAgentTokenParams{ID: id, UserID: t.userID})
	return rowsOrNotFound("delete agent token", n, err)
}

// TouchAgentToken records that one of the user's agent tokens was used now.
func (t *Tenant) TouchAgentToken(ctx context.Context, id string) error {
	n, err := t.s.q.TouchAgentToken(ctx, db.TouchAgentTokenParams{Now: t.nullNow(), ID: id, UserID: t.userID})
	return rowsOrNotFound("touch agent token", n, err)
}

// AgentTokenByHash returns the agent token with the hash, the scope of its
// user and the user, in one query, if the user is active and still signed
// in to Plex: when Plex refuses their account token, RevokePlexAccess
// deletes their credential, and their agent tokens stop working until they
// sign in again.
func (s *Store) AgentTokenByHash(ctx context.Context, tokenHash []byte) (AgentToken, *Tenant, User, error) {
	row, err := s.q.GetLiveAgentTokenByHash(ctx, tokenHash)
	if err != nil {
		return AgentToken{}, nil, User{}, notFound("agent token by hash", err)
	}
	return agentTokenFromRow(row.AgentToken), &Tenant{s: s, userID: row.User.ID}, userFromRow(row.User), nil
}

func agentTokenFromRow(r db.AgentToken) AgentToken {
	return AgentToken{
		ID: r.ID, UserID: r.UserID, Name: r.Name,
		CreatedAt: fromMillis(r.CreatedAt), LastUsedAt: nullMillis(r.LastUsedAt),
	}
}

// AgentTokenAliases returns the item IDs of an agent token's aliases: alias
// n is element n-1. Another user's token has none.
func (t *Tenant) AgentTokenAliases(ctx context.Context, tokenID string) ([]string, error) {
	ids, err := t.s.q.ListAgentTokenAliases(ctx, db.ListAgentTokenAliasesParams{TokenID: tokenID, UserID: t.userID})
	if err != nil {
		return nil, fmt.Errorf("list agent token aliases: %w", err)
	}
	return ids, nil
}

// AddAgentTokenAliases records new aliases of one of the user's agent
// tokens, in one transaction: ids[i] is alias first+i.
func (t *Tenant) AddAgentTokenAliases(ctx context.Context, tokenID string, first int, ids []string) error {
	tx, err := t.s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("add agent token aliases: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := t.s.q.WithTx(tx)
	for i, id := range ids {
		n, err := q.AddAgentTokenAlias(ctx, db.AddAgentTokenAliasParams{TokenID: tokenID, Alias: int64(first + i), ItemID: id, UserID: t.userID})
		if err := rowsOrNotFound("add agent token alias", n, err); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("add agent token aliases: %w", err)
	}
	return nil
}
