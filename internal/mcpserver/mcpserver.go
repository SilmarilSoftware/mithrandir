// Package mcpserver serves Mithrandir's library tools to MCP clients, such
// as Claude Code, over stateless streamable HTTP. Each request acts as the
// user of the agent token it carries (auth.RequireAgentToken puts them in
// the context), through that user's tenancy scope, and every library a tool
// names is checked with Plex as the web API checks it. The tools are the
// chat's own (internal/chat), each given a library argument, so the two
// stay one implementation. They read the library; none writes to Plex.
// Only this package imports the MCP SDK.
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
	"so pass aliases to inspect_items, similar_items and the rest. These tools only read: nothing here changes Plex."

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
	// Logger reports failures the client only sees as serverTrouble.
	Logger *slog.Logger

	tools []tool
	books books
}

// tool is a chat tool served with a library argument.
type tool struct {
	def  *mcp.Tool
	chat chat.Tool
	// ownerOnly tools run only for the owner of the library's server, as
	// chat offers them only to the owner.
	ownerOnly bool
}

// New returns a server for the chat's library tools.
func New(conns *connections.Service, embed func(ctx context.Context) (ai.EmbedModel, error), vectors *chat.Vectors, logger *slog.Logger) (*Server, error) {
	s := &Server{Connections: conns, Embed: embed, Vectors: vectors, Logger: logger}
	for _, t := range chat.LibraryTools() {
		def, err := toolDef(t)
		if err != nil {
			return nil, err
		}
		s.tools = append(s.tools, tool{def: def, chat: t})
	}
	list := chat.ListCollections()
	def, err := toolDef(list)
	if err != nil {
		return nil, err
	}
	def.Description += " Only for the owner of the library's Plex server."
	s.tools = append(s.tools, tool{def: def, chat: list, ownerOnly: true})
	return s, nil
}

// libraryArg is the argument every library tool adds.
const libraryArg = "library"

// toolDef describes a chat tool to MCP clients: its own input schema with a
// required library argument added.
func toolDef(t chat.Tool) (*mcp.Tool, error) {
	schema := ai.InputSchema(t.Input())
	props, _ := schema["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	if _, taken := props[libraryArg]; taken {
		return nil, fmt.Errorf("mcpserver: %s already has a %s argument", t.Name, libraryArg)
	}
	props[libraryArg] = map[string]any{"type": "string", "description": "The library's id, from list_libraries"}
	schema["properties"] = props
	required, _ := schema["required"].([]string)
	schema["required"] = append([]string{libraryArg}, required...)
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("mcpserver: schema of %s: %w", t.Name, err)
	}
	return &mcp.Tool{
		Name: t.Name, Description: t.Description, InputSchema: json.RawMessage(raw),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)},
	}, nil
}

var listLibrariesDef = &mcp.Tool{
	Name: "list_libraries",
	Description: "List the person's Plex libraries that Mithrandir reads, one per line: id, title, server, kind and role. " +
		"Pass an id as the library of every other tool. On a library whose role is owner, the person owns the Plex server " +
		"and can see its collections; on a shared one, only their own playlists.",
	InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)},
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
			return failed("only the owner of this library's Plex server can use " + t.def.Name), nil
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
