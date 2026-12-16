package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/errcode"
)

// PublicDemo is the public demo, which anyone on the internet may visit:
// every visitor is signed in as its owner, and only the changes that show
// what Mithrandir does, and reach no further than the demo's fake Plex,
// go through. Nil everywhere else.
type PublicDemo struct {
	// OwnerID is the user every visitor is signed in as.
	OwnerID string
	// ResetsAt is when the demo next starts afresh.
	ResetsAt time.Time
	// Prompts are the chat messages its chat offers, mentions written as
	// the composer sends them. FilmPrompt is the one a chat about a film
	// starts with. Chat refuses any other message.
	Prompts    []string
	FilmPrompt string
}

// asks reports whether text is one of the demo's prompts.
func (p *PublicDemo) asks(text string) bool {
	text = strings.TrimSpace(text)
	return text == p.FilmPrompt || slices.Contains(p.Prompts, text)
}

// demoAllowed are the unsafe operations the public demo lets visitors use:
// the ones that show what Mithrandir does and only change the demo's own
// database and fake Plex, which the demo resets. Every other POST, PUT,
// PATCH and DELETE, a new one included, answers 403 demo_mode, which the
// web app shows as a pop-up: deletes, settings, sign-in and sign-out,
// disconnecting and keys.
var demoAllowed = map[string]bool{
	"startDemoSession":   true,
	"createConversation": true, // only untitled
	"sendChatMessage":    true, // only the demo's prompts
	"stageChatDraft":     true,
	"editProposal":       true, // only its films
	"setProposalState":   true,
	"applyProposal":      true,
	"addProposalToPlex":  true,
	"categorizeLibrary":  true,
	"syncConnection":     true,
	"adoptOutput":        true,
	"updateOutputItems":  true,
	"pullOutput":         true,
	"resyncOutput":       true,
	"undoAutoAddition":   true,
}

// What the public demo says when it refuses.
const (
	demoRefusedMessage = "this is turned off in the demo, so it stays the same for everyone who visits"
	demoChatMessage    = "the demo's chat answers only the suggested questions"
	demoRenameMessage  = "renaming is turned off in the demo, so it stays the same for everyone who visits"
)

// demoRefused is the public demo's refusal, 403 demo_mode.
func demoRefused(message string) error {
	return huma.Error403Forbidden(errcode.New(errcode.DemoMode, message).Error())
}

// demoGuard refuses, on the public demo, every unsafe operation it does
// not allow. Elsewhere it lets everything through.
func demoGuard(api huma.API, demo *PublicDemo) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		op := ctx.Operation()
		if demo == nil || demoAllowed[op.OperationID] || !unsafeMethod(op.Method) {
			next(ctx)
			return
		}
		_ = huma.WriteErr(api, ctx, http.StatusForbidden, errcode.New(errcode.DemoMode, demoRefusedMessage).Error())
	}
}

func unsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// demoChatRefusal refuses a chat message the public demo has no answer for.
func (d Deps) demoChatRefusal(text string) error {
	if d.PublicDemo == nil || d.PublicDemo.asks(text) {
		return nil
	}
	return demoRefused(demoChatMessage)
}

type demoSessionOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie"`
}

// registerDemoSession adds the public demo's sign-in, which needs no Plex
// account. Anywhere else it answers 404.
func registerDemoSession(api huma.API, d Deps, limits *publicLimits) {
	huma.Register(api, huma.Operation{
		OperationID:   "startDemoSession",
		Method:        http.MethodPost,
		Path:          "/api/v1/auth/demo",
		Summary:       "Sign in to the public demo",
		Description:   "Only on the public demo, which signs every visitor in as its owner. Anywhere else it answers 404.",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusNotFound, http.StatusTooManyRequests},
		Middlewares:   limits.middlewares(api, func(l *publicLimits) *limiter { return l.demo }),
	}, d.startDemoSession)
}

// startDemoSession serves POST /api/v1/auth/demo.
func (d Deps) startDemoSession(ctx context.Context, _ *struct{}) (*demoSessionOutput, error) {
	if d.PublicDemo == nil {
		return nil, huma.Error404NotFound("this is not the public demo")
	}
	var started auth.Started
	t, err := d.Sessions.Store.Tenant(ctx, d.PublicDemo.OwnerID)
	if err == nil {
		started, err = d.Sessions.Start(ctx, t)
	}
	if err != nil {
		return nil, internalError(ctx, d, "start demo session", err)
	}
	return &demoSessionOutput{SetCookie: d.cookiesFor(ctx).SignedIn(started.Token, started.Session.AbsoluteExpiresAt)}, nil
}
