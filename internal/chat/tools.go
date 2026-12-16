// Package chat holds the chat agent's tools. A tool is defined once in Go:
// its input type gives the schema, and Call runs it with the caps every tool
// shares. The registry hands tools to the model as ai.Tool values, and is not
// tied to that caller, so another one (an MCP server, say) can serve the same
// tools. See docs/architecture.md, AI.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Catalog is the scoped library data the tools read. A *store.Tenant is
// one, so every read is the signed-in user's.
type Catalog interface {
	// UserID names whose catalog it is, to key what Vectors loads from it.
	UserID() string
	FilterItems(ctx context.Context, libraryID string, f store.ItemFilter, offset, limit int) (store.ItemPage, error)
	Item(ctx context.Context, libraryID, id string) (store.ItemDetail, error)
	ReadyEmbeddingIndex(ctx context.Context, libraryID string) (store.EmbeddingIndex, error)
	Embeddings(ctx context.Context, libraryID, fingerprint string) ([]store.ItemEmbedding, error)
	// The library's managed outputs and their recorded items, for
	// list_collections and draft_addition.
	LibraryManagedOutputs(ctx context.Context, libraryID string) ([]store.ManagedOutput, error)
	ManagedOutputItems(ctx context.Context, outputID string) ([]store.ProposalItem, error)
	// The candidate engine's input, for suggest_candidates.
	categorize.Source
}

// Limits caps what passes between the model and a tool, in bytes.
type Limits struct {
	// Args is the largest tool input accepted.
	Args int
	// Result is the largest tool result returned. Item budgets keep results
	// well under it; it is the backstop.
	Result int
}

// The caps a Session starts with.
const (
	DefaultArgBytes    = 2 << 10
	DefaultResultBytes = 16 << 10
)

// fixedTokens is the part of the window a chat call spends before any tool
// result: the system prompt and the tool schemas.
const fixedTokens = 1000

// maxResultTokens caps one tool result's cards on a large window, so a
// single call cannot fill the history.
const maxResultTokens = 4000

// Session is what the tools of one conversation share: the user's catalog,
// the conversation's library, the card budget and the aliases handed out.
type Session struct {
	Catalog Catalog
	// Embed returns the embed role's model, for search_library. It returns
	// store.ErrNotFound, or is nil, when no embed model is picked.
	Embed func(ctx context.Context) (ai.EmbedModel, error)
	// Vectors, if set, keeps the library's vectors loaded between searches;
	// without it each search reads them from the catalog.
	Vectors   *Vectors
	LibraryID string
	// Tier is how much detail filter results carry.
	Tier candidates.Tier
	// ItemTokens is the item budget of one tool result.
	ItemTokens int
	Limits     Limits
	Aliases    *Aliases
	// Owner is whether Plex reports the user as the server owner, who alone
	// may draft collections or additions to them.
	Owner bool
	// Kind is the library's kind, whose words the tools' results use.
	Kind media.Kind
	// Drafts are the conversation's current drafts, oldest first (see
	// CurrentDrafts). The turn adds the ones it saves.
	Drafts []SavedDraft

	// What the turn tools produced, for the agent loop to take.
	drafts   []Draft
	question string
	// The outputs mentions may name, loaded on the first one.
	mentionable []store.ManagedOutput
}

// NewSession sets up the tools of a conversation on libraryID for a model
// with the given context window (zero if unknown). aliases are the ones the
// conversation already handed out, or nil for a new conversation.
func NewSession(cat Catalog, libraryID string, window int, aliases *Aliases) *Session {
	if aliases == nil {
		aliases = NewAliases()
	}
	if window <= 0 {
		window = candidates.DefaultWindow
	}
	return &Session{
		Catalog: cat, LibraryID: libraryID, Tier: candidates.TierFor(window),
		ItemTokens: min(candidates.NewBudget(window, fixedTokens).Items, maxResultTokens),
		Limits:     Limits{Args: DefaultArgBytes, Result: DefaultResultBytes}, Aliases: aliases, Kind: media.Movie,
	}
}

// Aliases maps the short numbers the model sees on item cards to item IDs.
// An item keeps its alias for the whole conversation. It is safe for
// concurrent use.
type Aliases struct {
	mu   sync.Mutex
	ids  []string
	byID map[string]int
}

// NewAliases restores a conversation's aliases: alias n is ids[n-1].
func NewAliases(ids ...string) *Aliases {
	a := &Aliases{byID: make(map[string]int, len(ids))}
	for _, id := range ids {
		a.Alias(id)
	}
	return a
}

// Alias returns the item's alias, handing out the next one if it has none.
func (a *Aliases) Alias(id string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n, ok := a.byID[id]; ok {
		return n
	}
	a.ids = append(a.ids, id)
	a.byID[id] = len(a.ids)
	return len(a.ids)
}

// AliasIf offers keep the item's alias, or the one it would be handed next,
// and hands it out only if keep returns true. keep runs under the lock, so it
// must not call back into a.
func (a *Aliases) AliasIf(id string, keep func(alias int) bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n, ok := a.byID[id]; ok {
		return keep(n)
	}
	n := len(a.ids) + 1
	if !keep(n) {
		return false
	}
	a.ids = append(a.ids, id)
	a.byID[id] = n
	return true
}

// ID returns the item ID an alias stands for.
func (a *Aliases) ID(alias int) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if alias < 1 || alias > len(a.ids) {
		return "", false
	}
	return a.ids[alias-1], true
}

// IDs returns the item IDs in alias order, for saving with the conversation.
func (a *Aliases) IDs() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.ids...)
}

// Tool is one chat tool. Make one with Define.
type Tool struct {
	Name        string
	Description string
	// input is a zero value of the input type, for the schema.
	input any
	run   func(ctx context.Context, s *Session, raw json.RawMessage) (any, error)
}

// Define makes a tool whose input is decoded into an In. The input schema
// is generated from In, so it is written once, in Go.
func Define[In any](name, description string, fn func(ctx context.Context, s *Session, in In) (any, error)) Tool {
	var zero In
	return Tool{Name: name, Description: description, input: zero,
		run: func(ctx context.Context, s *Session, raw json.RawMessage) (any, error) {
			var in In
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, fmt.Errorf("invalid input for %s: %w", name, err)
			}
			return fn(ctx, s, in)
		}}
}

// Input returns a zero value of the tool's input type, for a caller that
// generates the schema itself.
func (t Tool) Input() any { return t.input }

// errorResult is what the model reads when a tool fails.
type errorResult struct {
	Error string `json:"error"`
}

// errorJSON is the tool result that tells the model msg went wrong.
func errorJSON(msg string) json.RawMessage {
	out, _ := json.Marshal(errorResult{Error: msg}) // a struct of one string always marshals
	return out
}

// Call runs the tool for the session and never fails: input over the
// argument cap, input that does not decode, an error or panic inside the
// tool and a result over the result cap all become {"error": "..."} for the
// model to read.
func (t Tool) Call(ctx context.Context, s *Session, raw json.RawMessage) json.RawMessage {
	out, err := t.call(ctx, s, raw)
	if err == nil && len(out) > s.Limits.Result {
		err = fmt.Errorf("the %s result is %d bytes, over the limit of %d: ask for fewer items", t.Name, len(out), s.Limits.Result)
	}
	if err != nil {
		out = errorJSON(err.Error())
	}
	return out
}

func (t Tool) call(ctx context.Context, s *Session, raw json.RawMessage) (out json.RawMessage, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("tool %s failed: %v", t.Name, r)
		}
	}()
	if len(raw) > s.Limits.Args {
		return nil, fmt.Errorf("the %s input is %d bytes, over the limit of %d", t.Name, len(raw), s.Limits.Args)
	}
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	res, err := t.run(ctx, s, raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(res)
}

// Registry is a set of tools by name.
type Registry struct {
	tools  []Tool
	byName map[string]Tool
}

// ErrDuplicateTool is returned for a registry given two tools of one name.
var ErrDuplicateTool = errors.New("chat: two tools have the same name")

// NewRegistry holds tools, in order.
func NewRegistry(tools ...Tool) (*Registry, error) {
	r := &Registry{byName: make(map[string]Tool, len(tools))}
	for _, t := range tools {
		if _, ok := r.byName[t.Name]; ok {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateTool, t.Name)
		}
		r.tools = append(r.tools, t)
		r.byName[t.Name] = t
	}
	return r, nil
}

// Tools returns the tools in order.
func (r *Registry) Tools() []Tool { return append([]Tool(nil), r.tools...) }

// Lookup returns the tool of a name.
func (r *Registry) Lookup(name string) (Tool, bool) {
	t, ok := r.byName[name]
	return t, ok
}

// AITools returns the tools bound to a session, for an ai.Request.
func (r *Registry) AITools(s *Session) []ai.Tool {
	out := make([]ai.Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, ai.NewRawTool(t.Name, t.Description, t.input, func(ctx context.Context, raw json.RawMessage) (any, error) {
			return t.Call(ctx, s, raw), nil
		}))
	}
	return out
}
