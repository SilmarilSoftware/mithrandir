// Package auth signs people in and keeps them signed in.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// SetupLinkTTL is how long a setup link stays claimable after it is issued.
const SetupLinkTTL = 30 * time.Minute

// setupCapabilityBytes is the size of a setup capability before encoding.
const setupCapabilityBytes = 32

// ErrInvalidSetupLink means a setup capability is unknown, already claimed,
// replaced by a newer link, expired, or the instance already has users.
var ErrInvalidSetupLink = errors.New("auth: invalid setup link")

// Setup issues and claims the one-time link that makes the first admin.
// The capability travels in the link's URL fragment, so it never reaches
// server logs, and only its SHA-256 hash is stored.
type Setup struct {
	Store *store.Store
	Clock func() time.Time
	// Random supplies capability bytes; crypto/rand.Reader outside tests.
	Random io.Reader
}

// IssueLink returns a new setup link under publicURL if the instance has no
// users, revoking any earlier link, so each start rotates it. It returns ""
// when users exist.
func (s *Setup) IssueLink(ctx context.Context, publicURL string) (string, error) {
	has, err := s.Store.HasUsers(ctx)
	if err != nil {
		return "", err
	}
	if has {
		return "", nil
	}
	b := make([]byte, setupCapabilityBytes)
	if _, err := io.ReadFull(s.Random, b); err != nil {
		return "", fmt.Errorf("read setup capability: %w", err)
	}
	capability := base64.RawURLEncoding.EncodeToString(b)
	if _, err := s.Store.RotateSetupInvitation(ctx, HashCapability(capability), s.Clock().Add(SetupLinkTTL)); err != nil {
		return "", err
	}
	return strings.TrimRight(publicURL, "/") + "/setup#" + capability, nil
}

// Check returns when a setup capability expires if it can still be claimed,
// else ErrInvalidSetupLink.
func (s *Setup) Check(ctx context.Context, capability string) (time.Time, error) {
	inv, err := s.Store.LiveSetupInvitation(ctx, HashCapability(capability))
	if errors.Is(err, store.ErrNotFound) {
		return time.Time{}, ErrInvalidSetupLink
	}
	if err != nil {
		return time.Time{}, err
	}
	return inv.ExpiresAt, nil
}

// Claim consumes a setup capability and creates u as the first admin. It
// succeeds at most once per link; afterwards it returns ErrInvalidSetupLink.
func (s *Setup) Claim(ctx context.Context, capability string, u store.NewUser) (store.User, error) {
	user, err := s.Store.ClaimSetupInvitation(ctx, HashCapability(capability), u)
	if errors.Is(err, store.ErrNotFound) {
		return store.User{}, ErrInvalidSetupLink
	}
	return user, err
}

// HashCapability returns the SHA-256 hash under which a capability is stored.
func HashCapability(capability string) []byte {
	h := sha256.Sum256([]byte(capability))
	return h[:]
}
