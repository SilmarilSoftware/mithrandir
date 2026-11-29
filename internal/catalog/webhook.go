package catalog

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// WebhookDebounce is how long after a webhook queues a library's sync
// another webhook for that library queues none.
const WebhookDebounce = time.Minute

// EventLibraryNew is the only Plex webhook event that queues a sync.
const EventLibraryNew = "library.new"

// webhookSecretBytes is the entropy of a webhook secret.
const webhookSecretBytes = 32

// ErrWebhookSecret means a webhook carried no secret the instance knows:
// there is none, it was rotated, or its admin is no longer an active admin.
var ErrWebhookSecret = errors.New("catalog: unknown plex webhook secret")

// WebhookSecretAD binds the sealed webhook secret to its row.
func WebhookSecretAD() seal.AD {
	return seal.AD{Table: "plex_webhook", Column: "secret_sealed", ID: "1"}
}

// WebhookEvent is what Mithrandir reads from a Plex webhook: the event, and
// for library.new the server and section it names. Nothing else in the
// payload is trusted.
type WebhookEvent struct {
	Event      string
	ServerUUID string
	SectionKey string
}

// Webhook keeps the instance's Plex webhook secret and turns library.new
// events into syncs of the library's server, as the secret's admin.
type Webhook struct {
	Store   *store.Store
	Sealer  *seal.Sealer
	Catalog *Service
	Clock   func() time.Time
	// Random supplies secrets; crypto/rand.Reader outside tests.
	Random io.Reader
	Logger *slog.Logger

	mu sync.Mutex
	// queued is when a webhook last queued each library's sync.
	queued map[string]time.Time
}

// Rotate makes a new webhook secret owned by the admin, replacing any
// other, so the old URL stops working. It returns the new secret.
func (w *Webhook) Rotate(ctx context.Context, a *store.Admin) (string, store.PlexWebhook, error) {
	b := make([]byte, webhookSecretBytes)
	if _, err := io.ReadFull(w.Random, b); err != nil {
		return "", store.PlexWebhook{}, fmt.Errorf("make webhook secret: %w", err)
	}
	secret := base64.RawURLEncoding.EncodeToString(b)
	sealed, err := w.Sealer.Seal([]byte(secret), WebhookSecretAD())
	if err != nil {
		return "", store.PlexWebhook{}, err
	}
	if err := a.SavePlexWebhook(ctx, sealed); err != nil {
		return "", store.PlexWebhook{}, err
	}
	return w.Status(ctx, a)
}

// Status returns the webhook secret and when an event last arrived, or
// store.ErrNotFound before an admin makes one.
func (w *Webhook) Status(ctx context.Context, a *store.Admin) (string, store.PlexWebhook, error) {
	hook, err := a.PlexWebhook(ctx)
	if err != nil {
		return "", store.PlexWebhook{}, err
	}
	secret, err := w.Sealer.Open(hook.SecretSealed, WebhookSecretAD())
	if err != nil {
		return "", store.PlexWebhook{}, fmt.Errorf("open webhook secret: %w", err)
	}
	return string(secret), hook, nil
}

// Check returns the scope of the admin who owns the webhook when secret is
// its secret, and ErrWebhookSecret otherwise.
func (w *Webhook) Check(ctx context.Context, secret string) (*store.Tenant, error) {
	hook, err := w.Store.PlexWebhook(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrWebhookSecret
	}
	if err != nil {
		return nil, err
	}
	want, err := w.Sealer.Open(hook.SecretSealed, WebhookSecretAD())
	if err != nil {
		return nil, fmt.Errorf("open webhook secret: %w", err)
	}
	if subtle.ConstantTimeCompare(want, []byte(secret)) != 1 {
		return nil, ErrWebhookSecret
	}
	tn, err := w.Store.Tenant(ctx, hook.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrWebhookSecret
	}
	return tn, err
}

// Receive records that an event arrived and, for library.new on an enabled
// library of one of the admin's connections, queues a sync of its server
// unless a webhook queued one for that library within WebhookDebounce. It
// reports whether it queued one. Any other event, server or library is
// ignored.
func (w *Webhook) Receive(ctx context.Context, tn *store.Tenant, ev WebhookEvent) (bool, error) {
	if err := w.Store.TouchPlexWebhook(ctx); err != nil {
		return false, err
	}
	if ev.Event != EventLibraryNew {
		return false, nil
	}
	lib, err := w.library(ctx, tn, ev)
	if err != nil || lib.ID == "" {
		return false, err
	}
	if !w.due(lib.ID) {
		return false, nil
	}
	_, started, err := w.Catalog.StartScheduledSync(ctx, tn, lib.ConnectionID)
	if err != nil {
		return false, err
	}
	if started {
		w.mark(lib.ID)
		w.Logger.InfoContext(ctx, "plex webhook queued a sync", "library_id", lib.ID, "connection_id", lib.ConnectionID)
	}
	return started, nil
}

// library finds the enabled library the event names, or the zero Library.
func (w *Webhook) library(ctx context.Context, tn *store.Tenant, ev WebhookEvent) (store.Library, error) {
	conns, err := tn.PlexConnections(ctx)
	if err != nil {
		return store.Library{}, err
	}
	connID := ""
	for _, c := range conns {
		if c.MachineIdentifier == ev.ServerUUID {
			connID = c.ID
		}
	}
	if connID == "" {
		w.Logger.InfoContext(ctx, "plex webhook for a server with no connection ignored")
		return store.Library{}, nil
	}
	libs, err := tn.Libraries(ctx)
	if err != nil {
		return store.Library{}, err
	}
	for _, l := range libs {
		if l.ConnectionID == connID && l.SectionKey == ev.SectionKey && l.Enabled {
			return l, nil
		}
	}
	w.Logger.InfoContext(ctx, "plex webhook for an unknown or turned off library ignored", "connection_id", connID)
	return store.Library{}, nil
}

// due reports whether no webhook queued the library's sync within
// WebhookDebounce.
func (w *Webhook) due(libraryID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	last, ok := w.queued[libraryID]
	return !ok || w.Clock().Sub(last) >= WebhookDebounce
}

// mark records that a webhook queued the library's sync now, and forgets
// libraries whose debounce has passed.
func (w *Webhook) mark(libraryID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.Clock()
	if w.queued == nil {
		w.queued = map[string]time.Time{}
	}
	for id, at := range w.queued {
		if now.Sub(at) >= WebhookDebounce {
			delete(w.queued, id)
		}
	}
	w.queued[libraryID] = now
}
