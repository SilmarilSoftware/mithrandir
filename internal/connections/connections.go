// Package connections discovers the Plex servers a user can reach and
// connects them: it checks each advertised endpoint's identity, prefers
// local direct, then remote direct, then relay, and records the user's role
// on the server with its sealed server token.
package connections

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// EntitlementTTL is how long a check of the user's access to a server
// stays fresh. A tenant request on an older one checks again with plex.tv.
const EntitlementTTL = 15 * time.Minute

// identityTimeout bounds the identity check on one endpoint, so a dead
// address does not hold up the next one for the client's full timeout.
const identityTimeout = 10 * time.Second

var (
	// ErrNoServer means plex.tv does not list that server for the user.
	ErrNoServer = errors.New("connections: no such server")
	// ErrUnreachable means no advertised endpoint answered as that server.
	ErrUnreachable = errors.New("connections: no endpoint answered as this server")
	// ErrRevoked means plex.tv refused the user's account token. Their
	// credential and every session are revoked: they must sign in again.
	ErrRevoked = errors.New("connections: plex refused the account token")
	// ErrNoAccess means plex.tv no longer lists the server for the user.
	ErrNoAccess = errors.New("connections: no access to this server")
	// ErrCheckFailed means access could not be checked, so it is denied.
	ErrCheckFailed = errors.New("connections: could not check access with plex")
)

// ServerTokenAD binds a sealed server token to its connection row.
func ServerTokenAD(connectionID string) seal.AD {
	return seal.AD{Table: "plex_connections", Column: "server_token_sealed", ID: connectionID}
}

// Service lists and connects a user's Plex servers.
type Service struct {
	TV     plex.TV
	Sealer *seal.Sealer
	// NewPMS returns a client for one server endpoint. Outside tests it
	// dials through the SSRF guard.
	NewPMS func(baseURL, token string) (*plex.PMSClient, error)
	Clock  func() time.Time
	NewID  func() string
}

// Server is a Plex server plex.tv lists for the user. ConnectionID is set
// once the user has connected it. Unlisted marks a server the user is
// connected to that plex.tv no longer lists, which they can only
// disconnect.
type Server struct {
	MachineIdentifier string
	Name              string
	Role              store.PlexRole
	ConnectionID      string
	Unlisted          bool
}

// Endpoint is one advertised address, with its kind.
type Endpoint struct {
	URI  string
	Kind string
}

// Servers lists the servers the user owns or has been shared, then any
// server they are connected to that plex.tv no longer lists. Like every
// plex.tv call here, a refused account token is ErrRevoked.
func (s *Service) Servers(ctx context.Context, tn *store.Tenant) ([]Server, error) {
	servers, err := s.resources(ctx, tn)
	if err != nil {
		return nil, err
	}
	conns, err := tn.PlexConnections(ctx)
	if err != nil {
		return nil, err
	}
	connected := make(map[string]string, len(conns))
	for _, c := range conns {
		connected[c.MachineIdentifier] = c.ID
	}
	out := make([]Server, 0, len(servers))
	listed := make(map[string]bool, len(servers))
	for _, sv := range servers {
		listed[sv.ClientIdentifier] = true
		out = append(out, Server{
			MachineIdentifier: sv.ClientIdentifier, Name: sv.Name, Role: role(sv),
			ConnectionID: connected[sv.ClientIdentifier],
		})
	}
	for _, c := range conns {
		if !listed[c.MachineIdentifier] {
			out = append(out, Server{
				MachineIdentifier: c.MachineIdentifier, Name: c.Name, Role: c.Role,
				ConnectionID: c.ID, Unlisted: true,
			})
		}
	}
	return out, nil
}

// Connect verifies the server's endpoints in order of preference and saves
// the first one whose identity matches, with the user's role and the sealed
// server token. Connecting again refreshes the same connection.
func (s *Service) Connect(ctx context.Context, tn *store.Tenant, machineIdentifier string) (store.PlexConnection, error) {
	servers, err := s.resources(ctx, tn)
	if err != nil {
		return store.PlexConnection{}, err
	}
	i := slices.IndexFunc(servers, func(sv plex.Server) bool { return sv.ClientIdentifier == machineIdentifier })
	if i < 0 {
		return store.PlexConnection{}, ErrNoServer
	}
	sv := servers[i]
	ep, err := s.verify(ctx, sv)
	if err != nil {
		return store.PlexConnection{}, err
	}
	id := s.NewID()
	if existing, err := tn.PlexConnectionByMachine(ctx, sv.ClientIdentifier); err == nil {
		id = existing.ID
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.PlexConnection{}, err
	}
	token, err := s.Sealer.Seal([]byte(sv.AccessToken), ServerTokenAD(id))
	if err != nil {
		return store.PlexConnection{}, fmt.Errorf("seal server token: %w", err)
	}
	return tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: id, MachineIdentifier: sv.ClientIdentifier, Name: sv.Name, Role: role(sv),
		BaseURL: ep.URI, EndpointKind: ep.Kind, ServerTokenSealed: token, VerifiedAt: s.Clock(),
	})
}

// Entitled returns one of the user's connections if their access to the
// server was checked within EntitlementTTL. Otherwise it checks again with
// plex.tv, refreshing the user's role and server token, and fails closed:
// ErrCheckFailed if plex.tv cannot answer, ErrNoAccess if it no longer
// lists the server, ErrRevoked if it refuses the account token. Losing the
// server, or the owner role on it, turns off the auto-apply rules of its
// outputs. A connection the user does not have is store.ErrNotFound.
func (s *Service) Entitled(ctx context.Context, tn *store.Tenant, connectionID string) (store.PlexConnection, error) {
	c, err := tn.PlexConnection(ctx, connectionID)
	if err != nil {
		return store.PlexConnection{}, err
	}
	now := s.Clock()
	if age := now.Sub(c.VerifiedAt); age >= 0 && age < EntitlementTTL {
		return c, nil
	}
	servers, err := s.resources(ctx, tn)
	if errors.Is(err, ErrRevoked) {
		return store.PlexConnection{}, err
	}
	if err != nil {
		return store.PlexConnection{}, fmt.Errorf("%w: %w", ErrCheckFailed, err)
	}
	i := slices.IndexFunc(servers, func(sv plex.Server) bool { return sv.ClientIdentifier == c.MachineIdentifier })
	if i < 0 {
		if err := tn.TurnOffConnectionAutoApply(ctx, c.ID, store.AutoApplyOffLostAccess); err != nil {
			return store.PlexConnection{}, err
		}
		return store.PlexConnection{}, ErrNoAccess
	}
	token, err := s.Sealer.Seal([]byte(servers[i].AccessToken), ServerTokenAD(c.ID))
	if err != nil {
		return store.PlexConnection{}, fmt.Errorf("seal server token: %w", err)
	}
	c.Role, c.ServerTokenSealed, c.VerifiedAt = role(servers[i]), token, now
	return tn.SavePlexConnection(ctx, c)
}

// verify returns the first preferred endpoint whose /identity reports the
// server's machine identifier.
func (s *Service) verify(ctx context.Context, sv plex.Server) (Endpoint, error) {
	for _, ep := range Endpoints(sv.Connections) {
		pms, err := s.NewPMS(ep.URI, sv.AccessToken)
		if err != nil {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, identityTimeout)
		got, err := pms.Identity(cctx)
		cancel()
		if err == nil && got.MachineIdentifier == sv.ClientIdentifier {
			return ep, nil
		}
	}
	return Endpoint{}, ErrUnreachable
}

// Endpoints orders a server's connections: local direct, then remote
// direct, then relay, keeping plex.tv's order within each kind.
func Endpoints(conns []plex.Connection) []Endpoint {
	rank := map[string]int{store.EndpointLocal: 0, store.EndpointRemote: 1, store.EndpointRelay: 2}
	out := make([]Endpoint, 0, len(conns))
	for _, c := range conns {
		if c.URI == "" {
			continue
		}
		kind := store.EndpointRemote
		switch {
		case c.Relay:
			kind = store.EndpointRelay
		case c.Local:
			kind = store.EndpointLocal
		}
		out = append(out, Endpoint{URI: c.URI, Kind: kind})
	}
	slices.SortStableFunc(out, func(a, b Endpoint) int { return cmp.Compare(rank[a.Kind], rank[b.Kind]) })
	return out
}

func (s *Service) resources(ctx context.Context, tn *store.Tenant) ([]plex.Server, error) {
	cred, err := tn.PlexCredential(ctx)
	if err != nil {
		return nil, fmt.Errorf("plex credential: %w", err)
	}
	token, err := s.Sealer.Open(cred.AccountTokenSealed, auth.PlexTokenAD(tn.UserID()))
	if err != nil {
		return nil, fmt.Errorf("open plex credential: %w", err)
	}
	servers, err := s.TV.Resources(ctx, string(token))
	if errors.Is(err, plex.ErrUnauthorized) {
		if rerr := tn.RevokePlexAccess(ctx); rerr != nil {
			return nil, fmt.Errorf("plex refused the account token, and revoking it failed: %w", rerr)
		}
		return nil, ErrRevoked
	}
	return servers, err
}

func role(sv plex.Server) store.PlexRole {
	if sv.Owned {
		return store.PlexRoleOwner
	}
	return store.PlexRoleShared
}
