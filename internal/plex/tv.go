// Package plex holds Mithrandir's typed clients for plex.tv and the Plex
// Media Server. Each client takes its base URL, so tests point it at
// fakeplex.
package plex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultTVURL is the base URL of plex.tv.
const DefaultTVURL = "https://plex.tv"

// maxBody caps how much of a response is read. Large accounts have long
// resource lists, so this is generous.
const maxBody = 8 << 20

var (
	// ErrUnauthorized means Plex answered 401: the token is no longer valid.
	ErrUnauthorized = errors.New("plex: unauthorized")
	// ErrUnavailable means Plex answered 503.
	ErrUnavailable = errors.New("plex: unavailable")
)

// StatusError is a non-2xx answer from Plex. It matches ErrUnauthorized for
// 401 and ErrUnavailable for 503 under errors.Is.
type StatusError struct {
	Op   string
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("plex %s: status %d", e.Op, e.Code)
}

// Is maps 401 and 503 onto the sentinel errors.
func (e *StatusError) Is(target error) bool {
	switch target {
	case ErrUnauthorized:
		return e.Code == http.StatusUnauthorized
	case ErrUnavailable:
		return e.Code == http.StatusServiceUnavailable
	}
	return false
}

// Identity is how Mithrandir introduces itself to Plex. ClientIdentifier is
// the stable instance identifier kept in app_settings.
type Identity struct {
	ClientIdentifier string
	Product          string
	Version          string
	Platform         string
	Device           string
}

// PIN is a plex.tv sign-in PIN. AuthToken is empty until the user approves
// it on plex.tv.
type PIN struct {
	ID        int64
	Code      string
	AuthToken string
	ExpiresIn time.Duration
}

// User is the signed-in plex.tv account.
type User struct {
	ID       int64  `json:"id"`
	UUID     string `json:"uuid"`
	Username string `json:"username"`
	Title    string `json:"title"`
	Email    string `json:"email"`
	Thumb    string `json:"thumb"`
}

// Server is a Plex Media Server the account owns or has been shared.
// AccessToken is the token for that server and must be sealed at rest.
type Server struct {
	Name             string       `json:"name"`
	ClientIdentifier string       `json:"clientIdentifier"`
	ProductVersion   string       `json:"productVersion"`
	AccessToken      string       `json:"accessToken"`
	Owned            bool         `json:"owned"`
	Connections      []Connection `json:"connections"`
}

// Connection is one address plex.tv advertises for a server.
type Connection struct {
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	URI      string `json:"uri"`
	Local    bool   `json:"local"`
	Relay    bool   `json:"relay"`
}

// TV is the plex.tv API Mithrandir uses.
type TV interface {
	CreatePIN(ctx context.Context) (PIN, error)
	CheckPIN(ctx context.Context, id int64, code string) (PIN, error)
	User(ctx context.Context, token string) (User, error)
	Resources(ctx context.Context, token string) ([]Server, error)
}

// TVClient is the plex.tv client.
type TVClient struct {
	base *url.URL
	id   Identity
	hc   *http.Client
}

var _ TV = (*TVClient)(nil)

// NewTVClient returns a client for the plex.tv API at baseURL. A nil hc
// uses a client with a 30-second timeout.
func NewTVClient(baseURL string, id Identity, hc *http.Client) (*TVClient, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("plex.tv base URL: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("plex.tv base URL %q must be an absolute http or https URL", baseURL)
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &TVClient{base: u, id: id, hc: hc}, nil
}

type pinJSON struct {
	ID        int64   `json:"id"`
	Code      string  `json:"code"`
	AuthToken *string `json:"authToken"`
	ExpiresIn int     `json:"expiresIn"`
}

func (p pinJSON) pin() PIN {
	out := PIN{ID: p.ID, Code: p.Code, ExpiresIn: time.Duration(p.ExpiresIn) * time.Second}
	if p.AuthToken != nil {
		out.AuthToken = *p.AuthToken
	}
	return out
}

// CreatePIN starts a sign-in. The user approves the PIN on plex.tv.
func (c *TVClient) CreatePIN(ctx context.Context) (PIN, error) {
	var p pinJSON
	q := url.Values{"strong": {"true"}}
	if err := c.do(ctx, "create PIN", http.MethodPost, "/api/v2/pins", q, "", &p); err != nil {
		return PIN{}, err
	}
	return p.pin(), nil
}

// CheckPIN polls a PIN. The returned AuthToken is set once the user has
// approved it.
func (c *TVClient) CheckPIN(ctx context.Context, id int64, code string) (PIN, error) {
	var p pinJSON
	path := "/api/v2/pins/" + strconv.FormatInt(id, 10)
	if err := c.do(ctx, "check PIN", http.MethodGet, path, url.Values{"code": {code}}, "", &p); err != nil {
		return PIN{}, err
	}
	return p.pin(), nil
}

// User returns the account that token belongs to.
func (c *TVClient) User(ctx context.Context, token string) (User, error) {
	var u User
	if err := c.do(ctx, "user", http.MethodGet, "/api/v2/user", nil, token, &u); err != nil {
		return User{}, err
	}
	return u, nil
}

// Resources returns the servers the account owns or has been shared, with
// their connections and server tokens. Other resource kinds, such as
// players, are left out.
func (c *TVClient) Resources(ctx context.Context, token string) ([]Server, error) {
	var raw []struct {
		Server
		Provides string `json:"provides"`
	}
	q := url.Values{"includeHttps": {"1"}, "includeRelay": {"1"}}
	if err := c.do(ctx, "resources", http.MethodGet, "/api/v2/resources", q, token, &raw); err != nil {
		return nil, err
	}
	servers := make([]Server, 0, len(raw))
	for _, r := range raw {
		if provides(r.Provides, "server") {
			servers = append(servers, r.Server)
		}
	}
	return servers, nil
}

func provides(list, want string) bool {
	for _, p := range strings.Split(list, ",") {
		if strings.TrimSpace(p) == want {
			return true
		}
	}
	return false
}

// do sends one request and decodes a JSON answer into out.
func (c *TVClient) do(ctx context.Context, op, method, path string, q url.Values, token string, out any) error {
	return doJSON(ctx, c.hc, c.base, c.id, op, method, path, q, token, out)
}

// setHeaders adds the client's identity and, when set, the token.
func setHeaders(req *http.Request, id Identity, token string) {
	req.Header.Set("X-Plex-Client-Identifier", id.ClientIdentifier)
	req.Header.Set("X-Plex-Product", id.Product)
	req.Header.Set("X-Plex-Version", id.Version)
	req.Header.Set("X-Plex-Platform", id.Platform)
	req.Header.Set("X-Plex-Device", id.Device)
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
}

// doJSON sends one request to base+path and decodes a JSON answer into out,
// or discards the answer when out is nil.
// Tokens go in a header and never into error text.
func doJSON(ctx context.Context, hc *http.Client, base *url.URL, id Identity, op, method, path string, q url.Values, token string, out any) error {
	u := base.JoinPath(path) //nolint:gosec // G125: callers build path from literals and keys keyPath has checked are numeric
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return fmt.Errorf("plex %s: %w", op, err)
	}
	setHeaders(req, id, token)
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL carries no secret, but keep errors short
		}
		return fmt.Errorf("plex %s: %w", op, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return &StatusError{Op: op, Code: resp.StatusCode}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return fmt.Errorf("plex %s: decode: %w", op, err)
	}
	return nil
}
