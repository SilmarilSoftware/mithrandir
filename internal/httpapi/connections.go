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
	}, func(ctx context.Context, _ *struct{}) (*serversOutput, error) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("sign in to continue")
		}
		servers, err := d.Connections.Servers(ctx, p.Tenant)
		if err != nil {
			d.Logger.ErrorContext(ctx, "list plex servers", "err", err)
			return nil, huma.Error502BadGateway("could not reach Plex")
		}
		out := &serversOutput{}
		out.Body.Servers = make([]server, 0, len(servers))
		for _, s := range servers {
			sv := server{MachineIdentifier: s.MachineIdentifier, Name: s.Name, Role: string(s.Role)}
			if s.ConnectionID != "" {
				sv.ConnectionID = &s.ConnectionID
			}
			out.Body.Servers = append(out.Body.Servers, sv)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "connectServer",
		Method:      http.MethodPost,
		Path:        "/api/v1/servers/{machineIdentifier}/connect",
		Summary:     "Connect a Plex server, or refresh its connection",
		Description: "Checks /identity on each advertised endpoint, preferring local direct, then remote direct, then relay.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusBadGateway},
	}, func(ctx context.Context, in *connectInput) (*connectionOutput, error) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("sign in to continue")
		}
		c, err := d.Connections.Connect(ctx, p.Tenant, in.MachineIdentifier)
		switch {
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
	})

	huma.Register(api, huma.Operation{
		OperationID:   "syncConnection",
		Method:        http.MethodPost,
		Path:          "/api/v1/connections/{id}/sync",
		Summary:       "Sync a connected server's movie libraries in the background",
		Description:   "Queues a sync job. If one is already queued or running for this connection, returns that job with started false.",
		Tags:          tags,
		DefaultStatus: http.StatusAccepted,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, in *connectionInput) (*syncOutput, error) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("sign in to continue")
		}
		run, started, err := d.Catalog.StartSync(ctx, p.Tenant, in.ID)
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such connection")
		case err != nil:
			d.Logger.ErrorContext(ctx, "start sync", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		out := &syncOutput{}
		out.Body.Started = started
		out.Body.Job = events.Job{
			ID: run.ID, Type: run.Type, Status: string(run.Status), Attempts: run.Attempts,
			ProgressDone: run.ProgressDone, ProgressTotal: run.ProgressTotal, Error: run.Error,
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listConnections",
		Method:      http.MethodGet,
		Path:        "/api/v1/connections",
		Summary:     "The user's connected Plex servers",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized},
	}, func(ctx context.Context, _ *struct{}) (*connectionsOutput, error) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("sign in to continue")
		}
		conns, err := p.Tenant.PlexConnections(ctx)
		if err != nil {
			d.Logger.ErrorContext(ctx, "list plex connections", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		out := &connectionsOutput{}
		out.Body.Connections = make([]connection, 0, len(conns))
		for _, c := range conns {
			out.Body.Connections = append(out.Body.Connections, connectionJSON(c))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getConnection",
		Method:      http.MethodGet,
		Path:        "/api/v1/connections/{id}",
		Summary:     "One of the user's connected Plex servers",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, in *connectionInput) (*connectionOutput, error) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("sign in to continue")
		}
		c, err := p.Tenant.PlexConnection(ctx, in.ID)
		switch {
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such connection")
		case err != nil:
			d.Logger.ErrorContext(ctx, "get plex connection", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		return &connectionOutput{Body: connectionJSON(c)}, nil
	})
}
