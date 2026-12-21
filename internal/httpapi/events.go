package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
)

// keepAlive is how often an idle stream sends a comment, so reverse proxies
// do not close it.
const keepAlive = 25 * time.Second

// readyEvent is the first event on every stream. It means the subscription
// is live: anything published from now on reaches this stream.
type readyEvent struct{}

// registerEvents adds the session's Server-Sent Events stream.
func registerEvents(api huma.API, d Deps) {
	sse.Register(api, huma.Operation{
		OperationID: "streamEvents",
		Method:      http.MethodGet,
		Path:        "/api/v1/events",
		Summary:     "Live events for the signed-in user, such as job progress and chat replies",
		Description: "A Server-Sent Events stream. It starts with a ready event; " +
			"a job event follows each time one of the user's jobs starts, reports progress, is retried or finishes, " +
			"chat events carry each step of the user's chat turns as it happens, " +
			"an auto_added event follows each film a collection's auto-apply rule adds, " +
			"and a staged event follows each proposal staged outside a job, as an agent does over MCP. " +
			"The stream holds no history, so after reconnecting the client reloads job state and conversations from the API.",
		Tags:   []string{"events"},
		Errors: []int{http.StatusUnauthorized},
	}, map[string]any{
		"ready":      readyEvent{},
		"job":        events.Job{},
		"chat":       events.Chat{},
		"auto_added": events.AutoAdded{},
		"staged":     events.Staged{},
	}, func(ctx context.Context, _ *struct{}, send sse.Sender) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok || d.Events == nil {
			return
		}
		sub := d.Events.Subscribe(p.User.ID)
		defer sub.Close()
		if send.Data(readyEvent{}) != nil {
			return
		}
		ping := time.NewTicker(keepAlive)
		defer ping.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, open := <-sub.Events():
				if !open || send.Data(ev) != nil {
					return
				}
			case <-ping.C:
				if send.Comment("keep-alive") != nil {
					return
				}
			}
		}
	})
}
