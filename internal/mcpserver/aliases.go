package mcpserver

import (
	"context"
	"sync"

	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// books keeps each agent token's aliases in memory once loaded, so calls
// that run at once hand out numbers from one list.
type books struct {
	mu      sync.Mutex
	byToken map[string]*book
}

// book is one agent token's aliases, and how many of them are saved.
type book struct {
	tokenID string
	aliases *chat.Aliases
	// mu orders saves, so a later save never writes fewer aliases.
	mu    sync.Mutex
	saved int
}

// open returns the token's aliases, loading them on first use.
func (bs *books) open(ctx context.Context, tn *store.Tenant, tokenID string) (*book, error) {
	bs.mu.Lock()
	defer bs.mu.Unlock()
	if b, ok := bs.byToken[tokenID]; ok {
		return b, nil
	}
	ids, err := tn.AgentTokenAliases(ctx, tokenID)
	if err != nil {
		return nil, err
	}
	b := &book{tokenID: tokenID, aliases: chat.NewAliases(ids...), saved: len(ids)}
	if bs.byToken == nil {
		bs.byToken = map[string]*book{}
	}
	bs.byToken[tokenID] = b
	return b, nil
}

// save writes the aliases handed out since the last save.
func (b *book) save(ctx context.Context, tn *store.Tenant) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	ids := b.aliases.IDs()
	if len(ids) <= b.saved {
		return nil
	}
	if err := tn.AddAgentTokenAliases(ctx, b.tokenID, b.saved+1, ids[b.saved:]); err != nil {
		return err
	}
	b.saved = len(ids)
	return nil
}
