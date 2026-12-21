// Package mcpserver serves Mithrandir's library tools to MCP clients, such
// as Claude Code, over stateless streamable HTTP. Each request acts as the
// user of the agent token it carries (auth.RequireAgentToken puts them in
// the context), through that user's tenancy scope, and every library a tool
// names is checked with Plex as the web API checks it. The tools are the
// chat's own (internal/chat), each given a library argument, so the two
// stay one implementation. They read the library, and two of them send a
// proposal to the person's Review; none writes to Plex. Only this package
// imports the MCP SDK.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/version"
)

// agentWindow is the context window tool results are budgeted for. MCP
// clients run large hosted models; the chat's cap on one result still
// holds.
const agentWindow = 128_000

// instructions tell a client how the tools fit together.
const instructions = "Mithrandir curates the signed-in person's Plex libraries. " +
	"Start with list_libraries: every other tool takes a library id from it. " +
	"Item results are cards that start with a number, the item's alias. An item keeps its alias across calls, " +
	"so pass aliases to inspect_items, similar_items and the rest. " +
	"propose and propose_addition send a proposal to the person's Review in Mithrandir, where they approve or reject it. " +
	"Nothing here changes Plex: only the person's approval in Mithrandir does."

// Messages a tool answers with when it cannot run.
const (
	noLibrary      = "no library of yours has that id; call list_libraries for the ids"
	libraryOff     = "that library is turned off in Mithrandir, so it has nothing to read; turn it on in Mithrandir first"
	signedOut      = "Plex signed this person out of Mithrandir; they need to sign in to Mithrandir again"
	plexCheckLater = "Mithrandir could not check this person's access with Plex; try again later"
	serverTrouble  = "Mithrandir hit an error on its side; try again later"
)

// Server serves the tools. Make one with New.
type Server struct {
	// Connections checks the user's access to a library's Plex server.
	Connections *connections.Service
	// Embed returns the embed role's model, for search_library.
	Embed func(ctx context.Context) (ai.EmbedModel, error)
	// Vectors, if set, keeps libraries' vectors loaded between searches.
	Vectors *chat.Vectors
	// Events, if set, tells the person's open pages of a proposal staged.
	Events *events.Broker
	// Logger reports failures the client only sees as serverTrouble.
	Logger *slog.Logger

	tools   []tool
	stagers []stager
	books   books
}

// tool is a chat tool served with a library argument.
type tool struct {
	def  *mcp.Tool
	chat chat.Tool
	// ownerOnly tools run only for the owner of the library's server, as
	// chat offers them only to the owner.
	ownerOnly bool
}

// stager is a tool that stages a proposal in the person's Review, from a
// draft the chat's own checks make.
type stager struct {
	def       *mcp.Tool
	draft     func(ctx context.Context, s *chat.Session, raw json.RawMessage) (chat.Draft, error)
	ownerOnly bool
}

// ownerNote ends the description of a tool only the owner of the
// library's Plex server can use.
const ownerNote = " Only for the owner of the library's Plex server."

// New returns a server for the chat's library tools.
func New(conns *connections.Service, embed func(ctx context.Context) (ai.EmbedModel, error), vectors *chat.Vectors, broker *events.Broker, logger *slog.Logger) (*Server, error) {
	s := &Server{Connections: conns, Embed: embed, Vectors: vectors, Events: broker, Logger: logger}
	reads := append(chat.LibraryTools(), chat.ListCollections())
	for _, t := range reads {
		def, err := toolDef(t.Name, t.Description, t.Input(), readOnly)
		if err != nil {
			return nil, err
		}
		owner := t.Name == "list_collections"
		if owner {
			def.Description += ownerNote
		}
		s.tools = append(s.tools, tool{def: def, chat: t, ownerOnly: owner})
	}
	for _, st := range []struct {
		name, description string
		input             any
		draft             func(ctx context.Context, s *chat.Session, raw json.RawMessage) (chat.Draft, error)
		ownerOnly         bool
	}{
		{"propose", "Send a new collection or playlist to the person's Review in Mithrandir, where they approve or reject it. " +
			"Nothing changes in Plex unless they approve it there. Only the owner of the library's Plex server can have collections; " +
			"for anyone else, propose a playlist. Proposing the same title again while the first waits in Review stages nothing new.",
			chat.DraftInput{}, drafter((*chat.Session).Draft), false},
		{"propose_addition", "Send adding items to one of the library's existing collections, from list_collections, to the person's Review " +
			"in Mithrandir. Items already in it are left out. Nothing changes in Plex unless they approve it there." + ownerNote,
			chat.AdditionInput{}, drafter((*chat.Session).DraftAddition), true},
	} {
		def, err := toolDef(st.name, st.description, st.input, stages)
		if err != nil {
			return nil, err
		}
		s.stagers = append(s.stagers, stager{def: def, draft: st.draft, ownerOnly: st.ownerOnly})
	}
	return s, nil
}

// drafter decodes a stager's arguments for one of the chat's draft checks.
func drafter[In any](draft func(*chat.Session, context.Context, In) (chat.Draft, error)) func(context.Context, *chat.Session, json.RawMessage) (chat.Draft, error) {
	return func(ctx context.Context, s *chat.Session, raw json.RawMessage) (chat.Draft, error) {
		var in In
		if err := json.Unmarshal(raw, &in); err != nil {
			return chat.Draft{}, fmt.Errorf("the arguments do not fit the schema: %w", err)
		}
		return draft(s, ctx, in)
	}
}

// Tool annotations: the read tools change nothing; the stagers add a
// proposal to Review, and repeating one stages nothing new.
var (
	readOnly = &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)}
	stages   = &mcp.ToolAnnotations{IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}
)

// libraryArg is the argument every library tool adds.
const libraryArg = "library"

// toolDef describes a tool to MCP clients: the schema of its input with a
// required library argument added.
func toolDef(name, description string, input any, ann *mcp.ToolAnnotations) (*mcp.Tool, error) {
	schema := ai.InputSchema(input)
	props, _ := schema["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	if _, taken := props[libraryArg]; taken {
		return nil, fmt.Errorf("mcpserver: %s already has a %s argument", name, libraryArg)
	}
	props[libraryArg] = map[string]any{"type": "string", "description": "The library's id, from list_libraries"}
	schema["properties"] = props
	required, _ := schema["required"].([]string)
	schema["required"] = append([]string{libraryArg}, required...)
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("mcpserver: schema of %s: %w", name, err)
	}
	return &mcp.Tool{Name: name, Description: description, InputSchema: json.RawMessage(raw), Annotations: ann}, nil
}

var listLibrariesDef = &mcp.Tool{
	Name: "list_libraries",
	Description: "List the person's Plex libraries that Mithrandir reads, one per line: id, title, server, kind and role. " +
		"Pass an id as the library of every other tool. On a library whose role is owner, the person owns the Plex server " +
		"and can see its collections; on a shared one, only their own playlists.",
	InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	Annotations: readOnly,
}

// Handler serves MCP at the path it is mounted on. It expects the agent
// token's principal in the request context. It keeps no session between
// requests, so it needs no sticky routing and a restart drops nothing.
func (s *Server) Handler() http.Handler {
	return mcp.NewStreamableHTTPHandler(s.serverFor, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, Logger: s.Logger,
		// The SDK refuses a request that reached a loopback address with
		// another Host, against DNS rebinding of an unauthenticated local
		// server. That is every request through a reverse proxy on the same
		// host. Here a bearer token is required, and the router refuses
		// browser origins that are not Mithrandir's own.
		DisableLocalhostProtection: true,
	})
}

// serverFor makes the MCP server for one request, bound to its principal.
func (s *Server) serverFor(r *http.Request) *mcp.Server {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.AgentTokenID == "" {
		return nil
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "mithrandir", Title: "Mithrandir", Version: version.Version},
		&mcp.ServerOptions{Instructions: instructions, Logger: s.Logger})
	c := &caller{s: s, p: p}
	srv.AddTool(listLibrariesDef, c.listLibraries)
	for _, t := range s.tools {
		srv.AddTool(t.def, c.handler(t))
	}
	for _, st := range s.stagers {
		srv.AddTool(st.def, c.stage(st))
	}
	return srv
}

// caller runs tools for one request's principal.
type caller struct {
	s *Server
	p auth.Principal
}

// failed is a tool result telling the client's model what went wrong.
func failed(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}
}

// trouble logs a failure on Mithrandir's side and answers serverTrouble.
func (c *caller) trouble(ctx context.Context, op string, err error) *mcp.CallToolResult {
	c.s.Logger.ErrorContext(ctx, "mcp "+op, "err", err)
	return failed(serverTrouble)
}

// libraryLine is one library in list_libraries.
type libraryLine struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Server string `json:"server"`
	Kind   string `json:"kind"`
	Role   string `json:"role"`
	Note   string `json:"note,omitempty"`
}

func (c *caller) listLibraries(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	tn := c.p.Tenant
	libs, err := tn.Libraries(ctx)
	if err != nil {
		return c.trouble(ctx, "list libraries", err), nil
	}
	conns := map[string]*store.PlexConnection{}
	out := []libraryLine{}
	for _, lib := range libs {
		if !lib.Enabled {
			continue
		}
		conn, seen := conns[lib.ConnectionID]
		if !seen {
			got, msg, err := c.entitled(ctx, lib.ConnectionID)
			switch {
			case err != nil:
				return c.trouble(ctx, "check plex access", err), nil
			case msg == signedOut || msg == plexCheckLater:
				return failed(msg), nil
			case msg == "":
				conn = &got
			}
			conns[lib.ConnectionID] = conn
		}
		if conn == nil {
			continue // Plex no longer lists the server for them.
		}
		kind := media.Of(lib.MediaType)
		role := "shared"
		if conn.Role == store.PlexRoleOwner {
			role = "owner"
		}
		out = append(out, libraryLine{ID: lib.ID, Title: lib.Title, Server: conn.Name, Kind: kind.Library, Role: role, Note: kind.Notes})
	}
	// Lines of strings always marshal.
	raw, _ := json.Marshal(map[string]any{"libraries": out})
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, nil
}

// entitled checks the user's access to a server. msg says why a tool
// cannot use it; err is a failure on Mithrandir's side.
func (c *caller) entitled(ctx context.Context, connectionID string) (store.PlexConnection, string, error) {
	conn, err := c.s.Connections.Entitled(ctx, c.p.Tenant, connectionID)
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, connections.ErrNoAccess):
		return conn, noLibrary, nil
	case errors.Is(err, connections.ErrRevoked):
		return conn, signedOut, nil
	case errors.Is(err, connections.ErrCheckFailed):
		c.s.Logger.WarnContext(ctx, "mcp check plex access", "err", err)
		return conn, plexCheckLater, nil
	}
	return conn, "", err
}

func (c *caller) handler(t tool) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		libraryID, args, err := splitLibrary(req.Params.Arguments)
		if err != nil {
			return failed(err.Error()), nil
		}
		sess, b, msg, err := c.session(ctx, libraryID)
		if err != nil {
			return c.trouble(ctx, "open library", err), nil
		}
		if msg != "" {
			return failed(msg), nil
		}
		if t.ownerOnly && !sess.Owner {
			return failed(ownerOnly(t.def.Name)), nil
		}
		out := t.chat.Call(ctx, sess, args)
		// The aliases a result shows are saved before the client sees them.
		if err := b.save(ctx, c.p.Tenant); err != nil {
			return c.trouble(ctx, "save aliases", err), nil
		}
		res := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(out)}}}
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(out, &e) == nil && e.Error != "" {
			res.IsError = true
		}
		return res, nil
	}
}

// ownerOnly is the answer of an owner-only tool to anyone else.
func ownerOnly(tool string) string {
	return "only the owner of this library's Plex server can use " + tool
}

// stage serves a stager: the chat's checks make a draft, which goes to the
// person's Review as a proposal named for the agent token.
func (c *caller) stage(st stager) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		libraryID, args, err := splitLibrary(req.Params.Arguments)
		if err != nil {
			return failed(err.Error()), nil
		}
		sess, _, msg, err := c.session(ctx, libraryID)
		if err != nil {
			return c.trouble(ctx, "open library", err), nil
		}
		if msg != "" {
			return failed(msg), nil
		}
		if st.ownerOnly && !sess.Owner {
			return failed(ownerOnly(st.def.Name)), nil
		}
		if len(args) > sess.Limits.Args {
			return failed(fmt.Sprintf("the %s input is %d bytes, over the limit of %d", st.def.Name, len(args), sess.Limits.Args)), nil
		}
		d, err := st.draft(ctx, sess, args)
		if err != nil {
			return failed(err.Error()), nil
		}
		agent, err := c.agentName(ctx)
		if err != nil {
			return c.trouble(ctx, "get agent token", err), nil
		}
		p, created, err := c.p.Tenant.StageAgentProposal(ctx, libraryID, agent, store.NewProposal{
			Type: string(d.Type), Title: d.Title, Explanation: d.Explanation, Target: string(d.Target), ItemIDs: d.Items, OutputID: d.OutputID,
		})
		switch {
		case errors.Is(err, store.ErrUnknownItem):
			return failed("an item is no longer in this library; search again"), nil
		case errors.Is(err, store.ErrUnknownOutput):
			return failed("Mithrandir no longer manages that collection; call list_collections"), nil
		case err != nil:
			return c.trouble(ctx, "stage proposal", err), nil
		}
		note := "It waits in Mithrandir's Review. Nothing changes in Plex unless the person approves it there."
		if !created {
			note = "Review already has this proposal, waiting for the person, so nothing new was staged."
		} else if c.s.Events != nil {
			c.s.Events.Publish(c.p.User.ID, events.Staged{ProposalID: p.ID, LibraryID: libraryID})
		}
		// A proposal of strings and ints always marshals.
		raw, _ := json.Marshal(map[string]any{
			"proposal": p.ID, "title": p.Title, "target": p.Target, "items": len(p.ItemIDs), "staged": created, "note": note,
		})
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}, nil
	}
}

// agentName is the name of the request's agent token, which a proposal
// it stages carries into Review.
func (c *caller) agentName(ctx context.Context) (string, error) {
	tokens, err := c.p.Tenant.AgentTokens(ctx)
	if err != nil {
		return "", err
	}
	for _, t := range tokens {
		if t.ID == c.p.AgentTokenID {
			return t.Name, nil
		}
	}
	return "", fmt.Errorf("agent token %s: %w", c.p.AgentTokenID, store.ErrNotFound)
}

// splitLibrary takes the library argument out of a tool's arguments, and
// returns the rest for the chat tool.
func splitLibrary(raw json.RawMessage) (string, json.RawMessage, error) {
	args := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", nil, errors.New("the arguments must be a JSON object")
		}
	}
	var id string
	if err := json.Unmarshal(args[libraryArg], &id); err != nil || strings.TrimSpace(id) == "" {
		return "", nil, errors.New("give library, a library id from list_libraries")
	}
	delete(args, libraryArg)
	rest, _ := json.Marshal(args) // Values that just decoded always encode.
	return strings.TrimSpace(id), rest, nil
}

// session opens a library for the chat tools, as the person's chat would.
// msg says why it cannot; err is a failure on Mithrandir's side.
func (c *caller) session(ctx context.Context, libraryID string) (*chat.Session, *book, string, error) {
	tn := c.p.Tenant
	lib, err := tn.Library(ctx, libraryID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, noLibrary, nil
	}
	if err != nil {
		return nil, nil, "", err
	}
	if !lib.Enabled {
		return nil, nil, libraryOff, nil
	}
	conn, msg, err := c.entitled(ctx, lib.ConnectionID)
	if msg != "" || err != nil {
		return nil, nil, msg, err
	}
	b, err := c.s.books.open(ctx, tn, c.p.AgentTokenID)
	if err != nil {
		return nil, nil, "", err
	}
	sess := chat.NewSession(tn, lib.ID, agentWindow, b.aliases)
	sess.Owner = conn.Role == store.PlexRoleOwner
	sess.Kind = media.Of(lib.MediaType)
	sess.Embed = c.s.Embed
	sess.Vectors = c.s.Vectors
	return sess, b, "", nil
}
