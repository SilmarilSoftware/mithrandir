package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type server struct {
	MachineIdentifier string  `json:"machineIdentifier" doc:"Plex machine identifier"`
	Name              string  `json:"name"`
	Role              string  `json:"role" enum:"owner,shared" doc:"The user's role on this server, as Plex reports it"`
	ConnectionID      *string `json:"connectionId" doc:"The user's connection to this server, or null if not connected"`
	Listed            bool    `json:"listed" doc:"False for a connected server plex.tv no longer lists for the user: it can only be disconnected"`
}

type serversOutput struct {
	Body struct {
		Servers []server `json:"servers"`
	}
}

type connection struct {
	ID                string    `json:"id"`
	MachineIdentifier string    `json:"machineIdentifier"`
	Name              string    `json:"name"`
	Role              string    `json:"role" enum:"owner,shared"`
	Endpoint          string    `json:"endpoint" doc:"The server URL that passed the identity check"`
	EndpointKind      string    `json:"endpointKind" enum:"local,remote,relay"`
	VerifiedAt        time.Time `json:"verifiedAt"`
}

func connectionJSON(c store.PlexConnection) connection {
	return connection{
		ID: c.ID, MachineIdentifier: c.MachineIdentifier, Name: c.Name, Role: string(c.Role),
		Endpoint: c.BaseURL, EndpointKind: c.EndpointKind, VerifiedAt: c.VerifiedAt,
	}
}

type connectionOutput struct {
	Body connection
}

type connectionsOutput struct {
	Body struct {
		Connections []connection `json:"connections"`
	}
}

type syncOutput struct {
	Body struct {
		Job     events.Job `json:"job"`
		Started bool       `json:"started" doc:"False when a sync of this connection was already queued or running"`
	}
}

type connectInput struct {
	MachineIdentifier string `path:"machineIdentifier" maxLength:"200"`
}

type connectionInput struct {
	ID string `path:"id" maxLength:"64"`
}

// registerConnections adds discovery and connection of Plex servers.
func registerConnections(api huma.API, d Deps) {
	tags := []string{"connections"}
	huma.Register(api, huma.Operation{
		OperationID: "listServers",
		Method:      http.MethodGet,
		Path:        "/api/v1/servers",
		Summary:     "The Plex servers the user owns or has been shared",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusBadGateway},
	}, d.listServers)

	huma.Register(api, huma.Operation{
		OperationID: "connectServer",
		Method:      http.MethodPost,
		Path:        "/api/v1/servers/{machineIdentifier}/connect",
		Summary:     "Connect a Plex server, or refresh its connection",
		Description: "Checks /identity on each advertised endpoint, preferring local direct, then remote direct, then relay.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusBadGateway},
	}, d.connectServer)

	huma.Register(api, huma.Operation{
		OperationID:   "syncConnection",
		Method:        http.MethodPost,
		Path:          "/api/v1/connections/{id}/sync",
		Summary:       "Sync a connected server's movie and TV libraries in the background",
		Description:   "Queues a sync job. If one is already queued or running for this connection, returns that job with started false.",
		Tags:          tags,
		DefaultStatus: http.StatusAccepted,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, d.syncConnection)

	huma.Register(api, huma.Operation{
		OperationID: "listConnections",
		Method:      http.MethodGet,
		Path:        "/api/v1/connections",
		Summary:     "The user's connected Plex servers",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized},
	}, d.listConnections)

	huma.Register(api, huma.Operation{
		OperationID: "getConnection",
		Method:      http.MethodGet,
		Path:        "/api/v1/connections/{id}",
		Summary:     "One of the user's connected Plex servers",
		Description: "Checks the user's access with Plex again if the last check is 15 minutes old or more.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, d.getConnection)

	huma.Register(api, huma.Operation{
		OperationID: "disconnectConnection",
		Method:      http.MethodDelete,
		Path:        "/api/v1/connections/{id}",
		Summary:     "Disconnect a Plex server and delete what Mithrandir keeps for it",
		Description: "Deletes the user's connection with its libraries, films, indexes, proposals, chats and " +
			"managed outputs. Nothing changes in Plex, and other users' connections to the server stay. " +
			"The server can be connected again; it starts from a fresh sync.",
		Tags:          tags,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusNotFound},
	}, d.disconnectConnection)
}

// listServers serves GET /api/v1/servers.
func (d Deps) listServers(ctx context.Context, _ *struct{}) (*serversOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	servers, err := d.Connections.Servers(ctx, p.Tenant)
	if errors.Is(err, connections.ErrRevoked) {
		return nil, signedOut(ctx, d)
	}
	if err != nil {
		d.Logger.ErrorContext(ctx, "list plex servers", "err", err)
		return nil, huma.Error502BadGateway("could not reach Plex")
	}
	out := &serversOutput{}
	out.Body.Servers = make([]server, 0, len(servers))
	for _, s := range servers {
		sv := server{MachineIdentifier: s.MachineIdentifier, Name: s.Name, Role: string(s.Role), Listed: !s.Unlisted}
		if s.ConnectionID != "" {
			sv.ConnectionID = &s.ConnectionID
		}
		out.Body.Servers = append(out.Body.Servers, sv)
	}
	return out, nil
}

// connectServer serves POST /api/v1/servers/{machineIdentifier}/connect.
func (d Deps) connectServer(ctx context.Context, in *connectInput) (*connectionOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	c, err := d.Connections.Connect(ctx, p.Tenant, in.MachineIdentifier)
	switch {
	case errors.Is(err, connections.ErrRevoked):
		return nil, signedOut(ctx, d)
	case errors.Is(err, connections.ErrNoServer):
		return nil, huma.Error404NotFound("no such server")
	case errors.Is(err, connections.ErrUnreachable):
		return nil, huma.Error502BadGateway("no address Plex lists for this server answered as it")
	case err != nil:
		d.Logger.ErrorContext(ctx, "connect plex server", "err", err)
		return nil, huma.Error502BadGateway("could not reach Plex")
	}
	// The connection stands even if its first sync cannot be queued; the
	// user can start one again.
	if _, _, err := d.Catalog.StartSync(ctx, p.Tenant, c.ID); err != nil {
		d.Logger.ErrorContext(ctx, "start sync after connect", "err", err)
	}
	return &connectionOutput{Body: connectionJSON(c)}, nil
}

// syncConnection serves POST /api/v1/connections/{id}/sync.
func (d Deps) syncConnection(ctx context.Context, in *connectionInput) (*syncOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	run, started, err := d.Catalog.StartSync(ctx, p.Tenant, in.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such connection")
	case err != nil:
		return nil, internalError(ctx, d, "start sync", err)
	}
	out := &syncOutput{}
	out.Body.Started = started
	out.Body.Job = jobJSON(run)
	return out, nil
}

// listConnections serves GET /api/v1/connections.
func (d Deps) listConnections(ctx context.Context, _ *struct{}) (*connectionsOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	conns, err := p.Tenant.PlexConnections(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list plex connections", err)
	}
	out := &connectionsOutput{}
	out.Body.Connections = make([]connection, 0, len(conns))
	for _, c := range conns {
		out.Body.Connections = append(out.Body.Connections, connectionJSON(c))
	}
	return out, nil
}

// getConnection serves GET /api/v1/connections/{id}.
func (d Deps) getConnection(ctx context.Context, in *connectionInput) (*connectionOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	c, err := entitled(ctx, d, p, in.ID)
	if err != nil {
		return nil, err
	}
	return &connectionOutput{Body: connectionJSON(c)}, nil
}

// disconnectConnection serves DELETE /api/v1/connections/{id}. It needs no
// check with Plex: a user may always drop their own connection, even to a
// server they have lost access to.
func (d Deps) disconnectConnection(ctx context.Context, in *connectionInput) (*struct{}, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	// The delete runs to its end if the browser goes away, so a large
	// server is never left half removed.
	switch err := p.Tenant.DisconnectPlexConnection(context.WithoutCancel(ctx), in.ID); {
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such connection")
	case err != nil:
		return nil, internalError(ctx, d, "disconnect plex server", err)
	}
	d.Logger.InfoContext(ctx, "disconnected plex server", "connection", in.ID)
	return nil, nil
}

func jobJSON(run store.JobRun) events.Job {
	return events.Job{
		ID: run.ID, Type: run.Type, Status: string(run.Status), Attempts: run.Attempts,
		ProgressDone: run.ProgressDone, ProgressTotal: run.ProgressTotal, Error: run.Error,
		Trigger: events.TriggerOf(run.Scheduled),
	}
}

// entitled returns the principal's connection if their access to its server
// is fresh, checking again with Plex if needed. Every request that reads or
// acts on a connection's server goes through it. A connection the user does
// not have, or no longer has access to, is 404; a check that cannot finish
// denies access with 502; a refused Plex token signs the user out with 401.
func entitled(ctx context.Context, d Deps, p auth.Principal, connectionID string) (store.PlexConnection, error) {
	c, err := d.Connections.Entitled(ctx, p.Tenant, connectionID)
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, connections.ErrNoAccess):
		return store.PlexConnection{}, huma.Error404NotFound("no such connection")
	case errors.Is(err, connections.ErrRevoked):
		return store.PlexConnection{}, signedOut(ctx, d)
	case errors.Is(err, connections.ErrCheckFailed):
		d.Logger.WarnContext(ctx, "check plex access", "err", err)
		return store.PlexConnection{}, huma.Error502BadGateway("could not check your access with Plex")
	case err != nil:
		return store.PlexConnection{}, internalError(ctx, d, "check plex access", err)
	}
	return c, nil
}

// signedOut is the 401 for a user whose Plex token was refused: their
// sessions are already revoked, so the cookie is cleared too.
func signedOut(ctx context.Context, d Deps) error {
	return huma.ErrorWithHeaders(huma.Error401Unauthorized("Plex signed you out; sign in again"),
		d.cookiesFor(ctx).ClearedSessionHeader())
}
