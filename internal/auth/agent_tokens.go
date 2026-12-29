package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// AgentTokenPrefix starts every agent token, so a leaked one is easy to
// recognise and secret scanners can find it.
const AgentTokenPrefix = "mth_"

// ErrNoAgentToken means a request carries no live agent token: none, an
// unknown or revoked one, or one whose user is disabled.
var ErrNoAgentToken = errors.New("auth: no live agent token")

// AgentTokens makes and checks the tokens MCP clients send as bearer
// tokens. A token acts as its user with that user's own access; only its
// SHA-256 hash is stored. Every dependency is injected so tests control time
// and randomness.
type AgentTokens struct {
	Store *store.Store
	Clock func() time.Time
	// Random supplies token bytes; crypto/rand.Reader outside tests.
	Random io.Reader
}

// NewAgentToken is a token just made: Token is shown to its user once and
// never stored.
type NewAgentToken struct {
	Token      string
	AgentToken store.AgentToken
}

// Create makes an agent token for the tenant's user.
func (a *AgentTokens) Create(ctx context.Context, t *store.Tenant, name string) (NewAgentToken, error) {
	raw, err := randomToken(a.Random)
	if err != nil {
		return NewAgentToken{}, err
	}
	token := AgentTokenPrefix + raw
	at, err := t.CreateAgentToken(ctx, store.NewAgentToken{Name: strings.TrimSpace(name), TokenHash: hashToken(token)})
	if err != nil {
		return NewAgentToken{}, fmt.Errorf("create agent token: %w", err)
	}
	return NewAgentToken{Token: token, AgentToken: at}, nil
}

// Authenticate returns the principal for an agent token, or ErrNoAgentToken.
// It records when the token was last used, at most once a minute.
func (a *AgentTokens) Authenticate(ctx context.Context, token string) (Principal, error) {
	if !strings.HasPrefix(token, AgentTokenPrefix) {
		return Principal{}, ErrNoAgentToken
	}
	at, t, user, err := a.Store.AgentTokenByHash(ctx, hashToken(token))
	if err != nil {
		return Principal{}, noAgentToken("find agent token", err)
	}
	if now := a.Clock(); now.Sub(at.LastUsedAt) >= touchEvery {
		if err := t.TouchAgentToken(ctx, at.ID); err != nil {
			// Not found: revoked, or its user disabled, since the lookup.
			return Principal{}, noAgentToken("touch agent token", err)
		}
	}
	return Principal{Tenant: t, User: user, AgentTokenID: at.ID}, nil
}

// noAgentToken turns the store's not found into ErrNoAgentToken.
func noAgentToken(op string, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return ErrNoAgentToken
	}
	return fmt.Errorf("%s: %w", op, err)
}

// RequireAgentToken answers 401 unless the request carries a live agent
// token as "Authorization: Bearer <token>", and puts its principal in the
// context. It never reads the session cookie, so a browser cannot ride on
// it, and a principal it makes carries no CSRF token. tokens is called per
// request so the router can be built before the app has a store.
func RequireAgentToken(tokens func() *AgentTokens, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, err := tokens().Authenticate(r.Context(), bearerToken(r))
			if errors.Is(err, ErrNoAgentToken) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="mithrandir"`)
				problem(w, http.StatusUnauthorized, "send a Mithrandir agent token as a bearer token; make one in Settings")
				return
			}
			if err != nil {
				logger.ErrorContext(r.Context(), "authenticate agent token", "err", err)
				problem(w, http.StatusInternalServerError, "")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
		})
	}
}

// bearerToken returns the token of an "Authorization: Bearer" header, or "".
func bearerToken(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}
