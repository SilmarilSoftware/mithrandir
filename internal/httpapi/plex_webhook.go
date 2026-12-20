package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// plexWebhookPrefix is where Plex posts webhooks. The rest of the path is
// the secret, so the route skips the Origin check (Plex sends none) and the
// path is redacted wherever it is logged.
const plexWebhookPrefix = "/api/v1/webhooks/plex/"

// Webhook body limits: the JSON payload Mithrandir reads, and the whole
// body, which may carry a poster image it skips.
const (
	maxWebhookPayload = 1 << 20
	maxWebhookBody    = 16 << 20
)

// sectionIDPattern is a Plex library section ID.
var sectionIDPattern = regexp.MustCompile(`^[0-9]{1,10}$`)

// redactPath hides a webhook secret in a request path before it is logged.
func redactPath(p string) string {
	if strings.HasPrefix(p, plexWebhookPrefix) {
		return plexWebhookPrefix + "[redacted]"
	}
	return p
}

// skipOriginCheck runs check on every request but Plex's webhooks and MCP
// clients', which send no Origin. MCP has its own check (mcpOrigin).
func skipOriginCheck(check func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		checked := check(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, plexWebhookPrefix) || r.URL.Path == MCPPath {
				next.ServeHTTP(w, r)
				return
			}
			checked.ServeHTTP(w, r)
		})
	}
}

type plexWebhookInput struct {
	Secret string `path:"secret" doc:"The instance's webhook secret, from Settings"`
	event  catalog.WebhookEvent
	bad    error
}

// Resolve reads Plex's multipart body: only its JSON payload field, never
// more than maxWebhookBody. A body that is not a webhook is kept as bad for
// the handler, which answers 404 for a wrong secret before 400.
func (in *plexWebhookInput) Resolve(ctx huma.Context) []error {
	in.event, in.bad = parsePlexWebhook(ctx.Header("Content-Type"), ctx.BodyReader())
	return nil
}

func parsePlexWebhook(contentType string, body io.Reader) (catalog.WebhookEvent, error) {
	mt, params, err := mime.ParseMediaType(contentType)
	if err != nil || mt != "multipart/form-data" || params["boundary"] == "" {
		return catalog.WebhookEvent{}, errors.New("the body is not multipart form data")
	}
	mr := multipart.NewReader(io.LimitReader(body, maxWebhookBody), params["boundary"])
	for {
		part, err := mr.NextPart()
		if err != nil {
			return catalog.WebhookEvent{}, errors.New("the body has no payload field")
		}
		if part.FormName() != "payload" {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(part, maxWebhookPayload+1))
		if err != nil || len(raw) > maxWebhookPayload {
			return catalog.WebhookEvent{}, errors.New("the payload field is too large or cut off")
		}
		return decodePlexPayload(raw)
	}
}

func decodePlexPayload(raw []byte) (catalog.WebhookEvent, error) {
	var p struct {
		Event  string `json:"event"`
		Server struct {
			UUID string `json:"uuid"`
		} `json:"Server"`
		Metadata struct {
			LibrarySectionID json.RawMessage `json:"librarySectionID"`
		} `json:"Metadata"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.Event == "" {
		return catalog.WebhookEvent{}, errors.New("the payload is not a Plex event")
	}
	ev := catalog.WebhookEvent{Event: p.Event}
	if ev.Event != catalog.EventLibraryNew {
		return ev, nil
	}
	// Plex sends the section ID as a number; a string of digits is taken too.
	section := string(bytes.Trim(p.Metadata.LibrarySectionID, `"`))
	if p.Server.UUID == "" || len(p.Server.UUID) > 128 || !sectionIDPattern.MatchString(section) {
		return catalog.WebhookEvent{}, errors.New("the library.new payload lacks its server or library section")
	}
	ev.ServerUUID, ev.SectionKey = p.Server.UUID, section
	return ev, nil
}

// PlexWebhookStatus is the instance's Plex webhook as an admin sees it.
type PlexWebhookStatus struct {
	Path        *string    `json:"path" doc:"The webhook's path, secret included, to put after the public URL; null until an admin makes one"`
	LastEventAt *time.Time `json:"lastEventAt" doc:"When an event with the secret last arrived, or null"`
}

type plexWebhookOutput struct {
	Body PlexWebhookStatus
}

func webhookStatus(secret string, hook store.PlexWebhook) *plexWebhookOutput {
	out := &plexWebhookOutput{}
	path := plexWebhookPrefix + secret
	out.Body.Path = &path
	if !hook.LastEventAt.IsZero() {
		at := hook.LastEventAt
		out.Body.LastEventAt = &at
	}
	return out
}

// registerPlexWebhook adds the public route Plex posts webhooks to.
func registerPlexWebhook(api huma.API, d Deps, limits *publicLimits) {
	huma.Register(api, huma.Operation{
		OperationID: "receivePlexWebhook", Method: http.MethodPost, Path: plexWebhookPrefix + "{secret}",
		Summary: "Receive a Plex webhook",
		Description: "Plex posts multipart form data whose `payload` field is the event as JSON. " +
			"On `library.new` for an enabled library of the webhook admin's servers it queues a sync of that library, " +
			"unless one is still waiting to start; every other event is ignored. A wrong secret is 404.",
		Tags: []string{"webhooks"}, DefaultStatus: http.StatusOK,
		Errors:      []int{http.StatusBadRequest, http.StatusNotFound, http.StatusTooManyRequests},
		Middlewares: limits.middlewares(api, func(p *publicLimits) *limiter { return p.webhook }),
	}, d.receivePlexWebhook)
}

// receivePlexWebhook serves POST /api/v1/webhooks/plex/{secret}.
func (d Deps) receivePlexWebhook(ctx context.Context, in *plexWebhookInput) (*struct{}, error) {
	if d.PlexWebhook == nil {
		return nil, huma.Error404NotFound("no such webhook")
	}
	tn, err := d.PlexWebhook.Check(ctx, in.Secret)
	if errors.Is(err, catalog.ErrWebhookSecret) {
		return nil, huma.Error404NotFound("no such webhook")
	}
	if err != nil {
		return nil, internalError(ctx, d, "check plex webhook", err)
	}
	if in.bad != nil {
		return nil, huma.Error400BadRequest(in.bad.Error())
	}
	if _, err := d.PlexWebhook.Receive(ctx, tn, in.event); err != nil {
		return nil, internalError(ctx, d, "receive plex webhook", err)
	}
	return &struct{}{}, nil
}

// registerAdminPlexWebhook adds the admin's view of the webhook and its
// rotation.
func registerAdminPlexWebhook(api huma.API, d Deps) {
	tags := []string{"admin"}
	errs := []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	huma.Register(api, huma.Operation{
		OperationID: "getPlexWebhook", Method: http.MethodGet, Path: "/api/v1/admin/plex-webhook",
		Summary: "The instance's Plex webhook URL and when its last event arrived", Tags: tags, Errors: errs,
	}, d.getPlexWebhook)

	huma.Register(api, huma.Operation{
		OperationID: "rotatePlexWebhook", Method: http.MethodPost, Path: "/api/v1/admin/plex-webhook/rotate",
		Summary:     "Make a new Plex webhook secret",
		Description: "The old URL stops working at once. Webhooks then sync the servers of the admin who rotated it.",
		Tags:        tags, Errors: errs,
	}, d.rotatePlexWebhook)
}

// getPlexWebhook serves GET /api/v1/admin/plex-webhook.
func (d Deps) getPlexWebhook(ctx context.Context, _ *struct{}) (*plexWebhookOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	secret, hook, err := d.PlexWebhook.Status(ctx, a)
	if errors.Is(err, store.ErrNotFound) {
		return &plexWebhookOutput{}, nil
	}
	if err != nil {
		return nil, internalError(ctx, d, "get plex webhook", err)
	}
	return webhookStatus(secret, hook), nil
}

// rotatePlexWebhook serves POST /api/v1/admin/plex-webhook/rotate.
func (d Deps) rotatePlexWebhook(ctx context.Context, _ *struct{}) (*plexWebhookOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	secret, hook, err := d.PlexWebhook.Rotate(ctx, a)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("")
	}
	if err != nil {
		return nil, internalError(ctx, d, "rotate plex webhook", err)
	}
	return webhookStatus(secret, hook), nil
}
