// Package auth signs people in and keeps them signed in: opaque cookie
// sessions, CSRF tokens and the role checks on route groups. Session tokens
// are stored only as SHA-256 hashes; each session's CSRF token is sealed and
// bound to its row.
package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Session lifetimes. A session ends after IdleTimeout without a request, or
// AbsoluteTimeout after it started, whichever comes first.
const (
	IdleTimeout     = 30 * 24 * time.Hour
	AbsoluteTimeout = 90 * 24 * time.Hour
)

// touchEvery limits idle-expiry writes to one per session per minute.
const touchEvery = time.Minute

// tokenBytes is the size of session and CSRF tokens before encoding.
const tokenBytes = 32

// ErrNoSession means the request carries no live session: no token, an
// unknown or revoked one, an expired one, or one whose user is disabled.
var ErrNoSession = errors.New("auth: no live session")

var csrfAD = func(sessionID string) seal.AD {
	return seal.AD{Table: "auth_sessions", Column: "csrf_sealed", ID: sessionID}
}

// Sessions starts, checks and ends cookie sessions. Every dependency is
// injected so tests control time, IDs and randomness.
type Sessions struct {
	Store  *store.Store
	Sealer *seal.Sealer
	Clock  func() time.Time
	NewID  func() string
	// Random supplies token bytes; crypto/rand.Reader outside tests.
	Random io.Reader
}

// Principal is the signed-in user behind a request.
type Principal struct {
	Tenant    *store.Tenant
	User      store.User
	SessionID string
	// CSRFToken must accompany every unsafe request in this session.
	CSRFToken string
	// AgentTokenID names the agent token the request came with, for an MCP
	// client; SessionID and CSRFToken are then empty.
	AgentTokenID string
}

// Started is a new session: Token goes in the cookie and is never stored.
type Started struct {
	Token     string
	CSRFToken string
	Session   store.Session
}

// Start begins a session for the tenant's user.
func (s *Sessions) Start(ctx context.Context, t *store.Tenant) (Started, error) {
	token, err := s.randomToken()
	if err != nil {
		return Started{}, err
	}
	csrf, err := s.randomToken()
	if err != nil {
		return Started{}, err
	}
	id := s.NewID()
	sealed, err := s.Sealer.Seal([]byte(csrf), csrfAD(id))
	if err != nil {
		return Started{}, fmt.Errorf("seal csrf token: %w", err)
	}
	now := s.Clock()
	sess, err := t.CreateSession(ctx, store.NewSession{
		ID: id, TokenHash: hashToken(token), CSRFSealed: sealed,
		IdleExpiresAt: now.Add(IdleTimeout), AbsoluteExpiresAt: now.Add(AbsoluteTimeout),
	})
	if err != nil {
		return Started{}, fmt.Errorf("start session: %w", err)
	}
	return Started{Token: token, CSRFToken: csrf, Session: sess}, nil
}

// Authenticate returns the principal for a cookie token, or ErrNoSession. A
// live session's idle expiry moves forward, capped at its absolute expiry.
func (s *Sessions) Authenticate(ctx context.Context, token string) (Principal, error) {
	if token == "" {
		return Principal{}, ErrNoSession
	}
	sess, err := s.Store.SessionByTokenHash(ctx, hashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return Principal{}, ErrNoSession
	}
	if err != nil {
		return Principal{}, fmt.Errorf("find session: %w", err)
	}
	t, err := s.Store.Tenant(ctx, sess.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return Principal{}, ErrNoSession
	}
	if err != nil {
		return Principal{}, fmt.Errorf("tenant: %w", err)
	}
	user, err := t.User(ctx)
	if err != nil {
		return Principal{}, ErrNoSession
	}
	csrf, err := s.Sealer.Open(sess.CSRFSealed, csrfAD(sess.ID))
	if errors.Is(err, seal.ErrOpen) {
		// Sealed under another key, such as a demo restart with a kept
		// database: the session cannot be used, so the person signs in again.
		return Principal{}, ErrNoSession
	}
	if err != nil {
		return Principal{}, fmt.Errorf("open csrf token: %w", err)
	}
	if now := s.Clock(); now.Sub(sess.LastSeenAt) >= touchEvery {
		err := t.TouchSession(ctx, sess.ID, now.Add(IdleTimeout))
		if errors.Is(err, store.ErrNotFound) {
			// Revoked between the lookup and the touch, such as a logout
			// in another tab.
			return Principal{}, ErrNoSession
		}
		if err != nil {
			return Principal{}, fmt.Errorf("touch session: %w", err)
		}
	}
	return Principal{Tenant: t, User: user, SessionID: sess.ID, CSRFToken: string(csrf)}, nil
}

// End revokes the principal's session.
func (s *Sessions) End(ctx context.Context, p Principal) error {
	if err := p.Tenant.RevokeSession(ctx, p.SessionID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("end session: %w", err)
	}
	return nil
}

// ValidCSRF reports, in constant time, whether got is the principal's token.
func (p Principal) ValidCSRF(got string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(p.CSRFToken)) == 1
}

func (s *Sessions) randomToken() (string, error) { return randomToken(s.Random) }

func randomToken(random io.Reader) (string, error) {
	b := make([]byte, tokenBytes)
	if _, err := io.ReadFull(random, b); err != nil {
		return "", fmt.Errorf("read random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}
