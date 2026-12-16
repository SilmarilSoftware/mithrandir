package httpapi

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type listAllOutputsInput struct {
	Library string `query:"library" maxLength:"64" doc:"Only outputs of this library"`
	Kind    string `query:"kind" enum:"collection,playlist" doc:"Only collections or only playlists"`
}

// LibraryOutputSummary is a row of the output list across libraries: a
// library's row with its library's title.
type LibraryOutputSummary struct {
	OutputSummary
	LibraryTitle string `json:"libraryTitle"`
	MediaType    string `json:"mediaType" example:"movie" doc:"Its library's media type: movie, or show for a TV library"`
}

type listAllOutputsOutput struct {
	Body struct {
		Outputs []LibraryOutputSummary `json:"outputs" doc:"By title as Plex sorts it (case and a leading The, A or An ignored), from every library"`
	}
}

type listAllAdoptableInput struct {
	Library string `query:"library" maxLength:"64" doc:"Only what this library holds"`
}

// libraryAdoptable is a row of the adoptable list across libraries.
type libraryAdoptable struct {
	AdoptableOutput
	LibraryID    string `json:"libraryId"`
	LibraryTitle string `json:"libraryTitle"`
	MediaType    string `json:"mediaType" example:"movie" doc:"Its library's media type: movie, or show for a TV library"`
}

type listAllAdoptableOutput struct {
	Body struct {
		Adoptable []libraryAdoptable `json:"adoptable" doc:"By library title, then as each library's own list orders them"`
	}
}

// reachableLibrary is a library with the connection that decides what the
// user may see in it.
type reachableLibrary struct {
	lib  store.Library
	conn store.PlexConnection
}

// reachableLibraries returns the libraries the lists across libraries read,
// by title. Naming a library checks fresh access to its server, as the
// library's own lists do (404 when the user cannot reach it). Otherwise it
// is every live library with the role Plex last reported for its server,
// as the home summary and the proposal list across libraries use it, so a
// page that reads every library does not ask Plex once per server.
func reachableLibraries(ctx context.Context, d Deps, p auth.Principal, libraryID string) ([]reachableLibrary, error) {
	if libraryID != "" {
		_, conn, err := libraryAccess(ctx, d, libraryID)
		if err != nil {
			return nil, err
		}
		lib, err := p.Tenant.Library(ctx, libraryID)
		if err != nil {
			return nil, internalError(ctx, d, "get library", err)
		}
		return []reachableLibrary{{lib, conn}}, nil
	}
	conns, err := p.Tenant.PlexConnections(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list plex connections", err)
	}
	libs, err := p.Tenant.Libraries(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "list libraries", err)
	}
	out := make([]reachableLibrary, 0, len(libs))
	for _, l := range libs {
		i := slices.IndexFunc(conns, func(c store.PlexConnection) bool { return c.ID == l.ConnectionID })
		if i < 0 {
			continue
		}
		out = append(out, reachableLibrary{l, conns[i]})
	}
	return out, nil
}

// registerOutputsAcrossLibraries adds the lists of managed and adoptable
// outputs across every library, for the Collections page. Access follows
// the library's own lists: collections only on a server whose owner the
// user is, playlists only their own.
func registerOutputsAcrossLibraries(api huma.API, d Deps) {
	errs := []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway}
	huma.Register(api, huma.Operation{
		OperationID: "listAllOutputs",
		Method:      http.MethodGet,
		Path:        "/api/v1/outputs",
		Summary:     "The collections and playlists Mithrandir manages for the user in every library, optionally narrowed to one library or kind",
		Description: "Collections are listed only on a server Plex last reported the user owns, as getHome counts them; " +
			"naming a library checks again with Plex, as listLibraryOutputs does.",
		Tags:   []string{"outputs"},
		Errors: errs,
	}, d.listAllOutputs)

	huma.Register(api, huma.Operation{
		OperationID: "listAllAdoptableOutputs",
		Method:      http.MethodGet,
		Path:        "/api/v1/outputs/adoptable",
		Summary:     "Existing Plex collections and the user's own playlists in every library that Mithrandir could manage, optionally narrowed to one library",
		Description: "As each library's last sync saw them. Collections are listed only on a server Plex last reported the user owns; " +
			"naming a library checks again with Plex, as listAdoptableOutputs does.",
		Tags:   []string{"outputs"},
		Errors: errs,
	}, d.listAllAdoptableOutputs)
}

// listAllOutputs serves GET /api/v1/outputs.
func (d Deps) listAllOutputs(ctx context.Context, in *listAllOutputsInput) (*listAllOutputsOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	libs, err := reachableLibraries(ctx, d, p, in.Library)
	if err != nil {
		return nil, err
	}
	out := &listAllOutputsOutput{}
	out.Body.Outputs = []LibraryOutputSummary{}
	for _, rl := range libs {
		list, err := p.Tenant.LibraryManagedOutputs(ctx, rl.lib.ID)
		if err != nil {
			return nil, internalError(ctx, d, "list managed outputs", err)
		}
		for _, o := range list {
			if !outputVisible(o, rl.conn) || (in.Kind != "" && o.Kind != in.Kind) {
				continue
			}
			items, err := p.Tenant.ManagedOutputItems(ctx, o.ID)
			if err != nil {
				return nil, internalError(ctx, d, "list managed output items", err)
			}
			out.Body.Outputs = append(out.Body.Outputs, LibraryOutputSummary{
				OutputSummary: toOutputSummary(o, rl.conn, items), LibraryTitle: rl.lib.Title, MediaType: rl.lib.MediaType,
			})
		}
	}
	// By title, as each library's own list is.
	slices.SortFunc(out.Body.Outputs, func(a, b LibraryOutputSummary) int {
		return cmp.Or(compareTitles(a.Title, b.Title), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// listAllAdoptableOutputs serves GET /api/v1/outputs/adoptable.
func (d Deps) listAllAdoptableOutputs(ctx context.Context, in *listAllAdoptableInput) (*listAllAdoptableOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	libs, err := reachableLibraries(ctx, d, p, in.Library)
	if err != nil {
		return nil, err
	}
	out := &listAllAdoptableOutput{}
	out.Body.Adoptable = []libraryAdoptable{}
	for _, rl := range libs {
		list, err := p.Tenant.AdoptableOutputs(ctx, rl.lib.ID, rl.conn.Role == store.PlexRoleOwner)
		if err != nil {
			return nil, internalError(ctx, d, "list adoptable outputs", err)
		}
		for _, a := range list {
			out.Body.Adoptable = append(out.Body.Adoptable, libraryAdoptable{
				AdoptableOutput: toAdoptableOutput(a), LibraryID: rl.lib.ID, LibraryTitle: rl.lib.Title, MediaType: rl.lib.MediaType,
			})
		}
	}
	return out, nil
}
