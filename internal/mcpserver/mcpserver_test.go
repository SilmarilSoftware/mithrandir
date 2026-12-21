package mcpserver

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/chat"
)

func TestToolDefRefusesALibraryArgument(t *testing.T) {
	type input struct {
		Library string `json:"library"`
	}
	taken := chat.Define("taken", "A tool with its own library argument.",
		func(context.Context, *chat.Session, input) (any, error) { return nil, nil })
	if _, err := toolDef(taken.Name, taken.Description, taken.Input(), readOnly); err == nil || !strings.Contains(err.Error(), "taken") {
		t.Errorf("toolDef of a tool with a library argument = %v, want an error naming it", err)
	}
}

// The handler is mounted behind auth.RequireAgentToken; without the
// principal it puts in the context there is no server to answer.
func TestHandlerNeedsAnAgentPrincipal(t *testing.T) {
	s, err := New(nil, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("a request with no principal = %d %s, want 400", w.Code, w.Body)
	}
}
