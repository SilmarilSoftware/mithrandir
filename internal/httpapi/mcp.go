package httpapi

import (
	"net/http"
	"slices"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
)

// MCPPath is where MCP clients, such as Claude Code, reach Mithrandir's
// tools with an agent token.
const MCPPath = "/mcp"

// mcpOrigin refuses a request to MCPPath that a browser sends from a page
// other than Mithrandir's own addresses, as the MCP transport asks of a
// server against DNS rebinding. MCP clients send no Origin; the agent token
// is still required after it.
func mcpOrigin(addrs *auth.Addresses) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if o := r.Header.Get("Origin"); o != "" && !slices.Contains(addrs.All(), o) {
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
