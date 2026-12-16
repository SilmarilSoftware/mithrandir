package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Library is exported so the OpenAPI document lists its fields where it is
// embedded, as in the home summary; huma skips unexported embedded structs.
type Library struct {
	ID           string     `json:"id"`
	ConnectionID string     `json:"connectionId"`
	ServerName   string     `json:"serverName"`
	Title        string     `json:"title"`
	MediaType    string     `json:"mediaType" example:"movie"`
	Enabled      bool       `json:"enabled" doc:"Whether Mithrandir organises it; sync, indexing and auto-categorize skip a library that is off"`
	ItemCount    int64      `json:"itemCount" doc:"Items the last sync saw"`
	SyncedAt     *time.Time `json:"syncedAt" doc:"When a sync of this library last finished, or null"`
	SyncState    string     `json:"syncState" enum:"never,synced,syncing" doc:"syncing while a sync of its server is queued or running"`
}

type activeSync struct {
	ConnectionID string     `json:"connectionId"`
	Job          events.Job `json:"job"`
}

type librariesOutput struct {
	Body struct {
		Libraries []Library    `json:"libraries"`
		Syncs     []activeSync `json:"syncs" doc:"Queued or running syncs, one per connection at most"`
	}
}

type itemSummary struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Year  int    `json:"year" doc:"Release year, or 0 when unknown"`
}

type browseItem struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Year       int      `json:"year" doc:"Release year, or 0 when unknown"`
	Directors  []string `json:"directors"`
	Seasons    int      `json:"seasons" doc:"How many seasons a show has; 0 for a film"`
	InProposal bool     `json:"inProposal" doc:"Whether the item is in one of the user's proposals waiting for review"`
}

type itemsInput struct {
	ID         string `path:"id" maxLength:"64"`
	Query      string `query:"q" maxLength:"200" doc:"Only items whose title contains this, ignoring case, accents and punctuation; titles that start with it come first"`
	Decade     int    `query:"decade" minimum:"0" maximum:"9990" multipleOf:"10" doc:"Only items from this decade, such as 1920"`
	Genre      string `query:"genre" maxLength:"200" doc:"Only items of this genre, ignoring case"`
	Collection string `query:"collection" enum:"in,none" doc:"Only items in a Plex collection (in) or in none (none)"`
	Offset     int    `query:"offset" minimum:"0" default:"0"`
	Limit      int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

type libraryFilters struct {
	Decades []int    `json:"decades" doc:"The decades of the library's items, such as 1920, oldest first"`
	Genres  []string `json:"genres" doc:"The genres of the library's items, the most common first"`
}

type itemsOutput struct {
	Body struct {
		Items   []browseItem   `json:"items"`
		Total   int64          `json:"total" doc:"Items matching the query in all"`
		Offset  int            `json:"offset"`
		Limit   int            `json:"limit"`
		Filters libraryFilters `json:"filters" doc:"What the whole library can be filtered by, whatever this query"`
	}
}

type itemInput struct {
	LibraryID string `path:"id" maxLength:"64"`
	ItemID    string `path:"itemId" maxLength:"64"`
}

type itemDetail struct {
	ID          string         `json:"id"`
	Title       string         `json:"title"`
	Year        int            `json:"year" doc:"Release year, or 0 when unknown"`
	LibraryID   string         `json:"libraryId"`
	MediaType   string         `json:"mediaType" example:"movie" doc:"movie for a film, show for a TV show"`
	Seasons     int            `json:"seasons" doc:"How many seasons a show has; 0 for a film"`
	Episodes    int            `json:"episodes" doc:"How many episodes a show has; 0 for a film"`
	RatingKey   string         `json:"ratingKey" doc:"The item's key on its Plex server"`
	GUIDs       []string       `json:"guids" doc:"External IDs, such as imdb://tt0013442"`
	Directors   []string       `json:"directors"`
	Genres      []string       `json:"genres"`
	Cast        []string       `json:"cast"`
	Collections []string       `json:"collections" doc:"Titles of the Plex collections the item is in"`
	Proposals   []itemProposal `json:"proposals" doc:"The user's proposals the item is in, newest first, leaving out rejected ones"`
}

type itemProposal struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state" enum:"staged,approved,applying,apply_pending,applied,apply_uncertain"`
}

type itemOutput struct {
	Body itemDetail
}

// registerLibraries adds catalog browsing: libraries, their items and one
// item. Item routes check the user's access to the library's server first.
func registerLibraries(api huma.API, d Deps) {
	tags := []string{"libraries"}
	huma.Register(api, huma.Operation{
		OperationID: "listLibraries",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries",
		Summary:     "The user's synced libraries, with item counts and sync state",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized},
	}, d.listLibraries)

	huma.Register(api, huma.Operation{
		OperationID: "listLibraryItems",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries/{id}/items",
		Summary:     "A page of a library's items by title, optionally filtered by title, decade, genre or collection",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, d.listLibraryItems)

	huma.Register(api, huma.Operation{
		OperationID: "getLibraryItem",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries/{id}/items/{itemId}",
		Summary:     "One item of a library, with its people, genres, external IDs and collections",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, d.getLibraryItem)
}

// listLibraries serves GET /api/v1/libraries.
func (d Deps) listLibraries(ctx context.Context, _ *struct{}) (*librariesOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	out, err := listLibraries(ctx, p.Tenant)
	if err != nil {
		return nil, internalError(ctx, d, "list libraries", err)
	}
	return out, nil
}

// listLibraryItems serves GET /api/v1/libraries/{id}/items.
func (d Deps) listLibraryItems(ctx context.Context, in *itemsInput) (*itemsOutput, error) {
	p, _, err := libraryAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	q := store.ItemQuery{Text: in.Query, Decade: in.Decade, Genre: in.Genre, Collection: in.Collection}
	page, err := p.Tenant.BrowseItems(ctx, in.ID, q, in.Offset, in.Limit)
	if err != nil {
		return nil, internalError(ctx, d, "list library items", err)
	}
	filters, err := p.Tenant.LibraryFilters(ctx, in.ID)
	if err != nil {
		return nil, internalError(ctx, d, "list library filters", err)
	}
	out := &itemsOutput{}
	out.Body.Total, out.Body.Offset, out.Body.Limit = page.Total, in.Offset, in.Limit
	out.Body.Filters = libraryFilters{Decades: filters.Decades, Genres: filters.Genres}
	out.Body.Items = make([]browseItem, 0, len(page.Items))
	for _, it := range page.Items {
		out.Body.Items = append(out.Body.Items, browseItem{
			ID: it.ID, Title: it.Title, Year: it.Year, Directors: nonNilStrings(it.Directors), Seasons: it.Seasons,
			InProposal: it.InProposal,
		})
	}
	return out, nil
}

// getLibraryItem serves GET /api/v1/libraries/{id}/items/{itemId}.
func (d Deps) getLibraryItem(ctx context.Context, in *itemInput) (*itemOutput, error) {
	p, _, err := libraryAccess(ctx, d, in.LibraryID)
	if err != nil {
		return nil, err
	}
	it, err := p.Tenant.Item(ctx, in.LibraryID, in.ItemID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("no such item")
	}
	if err != nil {
		return nil, internalError(ctx, d, "get library item", err)
	}
	proposals := make([]itemProposal, 0, len(it.Proposals))
	for _, ip := range it.Proposals {
		proposals = append(proposals, itemProposal{ID: ip.ID, Title: ip.Title, State: ip.State})
	}
	return &itemOutput{Body: itemDetail{
		ID: it.ID, Title: it.Title, Year: it.Year, LibraryID: it.LibraryID, MediaType: it.MediaType,
		Seasons: it.Seasons, Episodes: it.Episodes, RatingKey: it.RatingKey, GUIDs: nonNilStrings(it.GUIDs),
		Directors: nonNilStrings(it.Directors), Genres: nonNilStrings(it.Genres),
		Cast: nonNilStrings(it.Cast), Collections: nonNilStrings(it.Collections), Proposals: proposals,
	}}, nil
}

func listLibraries(ctx context.Context, tn *store.Tenant) (*librariesOutput, error) {
	conns, err := tn.PlexConnections(ctx)
	if err != nil {
		return nil, err
	}
	out := &librariesOutput{}
	out.Body.Syncs = []activeSync{}
	names := map[string]string{}
	for _, c := range conns {
		names[c.ID] = c.Name
		run, err := tn.ActiveJobRun(ctx, catalog.SyncJobType, []byte(c.ID))
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out.Body.Syncs = append(out.Body.Syncs, activeSync{ConnectionID: c.ID, Job: jobJSON(run)})
	}
	libs, err := tn.LibrarySummaries(ctx)
	if err != nil {
		return nil, err
	}
	out.Body.Libraries = make([]Library, 0, len(libs))
	for _, l := range libs {
		syncing := slices.ContainsFunc(out.Body.Syncs, func(s activeSync) bool { return s.ConnectionID == l.ConnectionID })
		out.Body.Libraries = append(out.Body.Libraries, toLibrary(l, names[l.ConnectionID], syncing))
	}
	return out, nil
}

// toLibrary is a library for the browser; syncing is whether a sync of its
// server is queued or running.
func toLibrary(l store.LibrarySummary, serverName string, syncing bool) Library {
	lib := Library{
		ID: l.ID, ConnectionID: l.ConnectionID, ServerName: serverName, Title: l.Title,
		MediaType: l.MediaType, Enabled: l.Enabled, ItemCount: l.ItemCount, SyncState: "never",
	}
	if !l.SyncedAt.IsZero() {
		lib.SyncedAt, lib.SyncState = &l.SyncedAt, "synced"
	}
	if syncing {
		lib.SyncState = "syncing"
	}
	return lib
}

// libraryAccess returns the principal and the library's server connection
// if the library is theirs and their access to its server is fresh. A
// foreign library is 404.
func libraryAccess(ctx context.Context, d Deps, libraryID string) (auth.Principal, store.PlexConnection, error) {
	p, _, conn, err := libraryAccessOf(ctx, d, libraryID)
	return p, conn, err
}

// libraryAccessOf is libraryAccess that also returns the library.
func libraryAccessOf(ctx context.Context, d Deps, libraryID string) (auth.Principal, store.Library, store.PlexConnection, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return p, store.Library{}, store.PlexConnection{}, huma.Error401Unauthorized("sign in to continue")
	}
	lib, err := p.Tenant.Library(ctx, libraryID)
	if errors.Is(err, store.ErrNotFound) {
		return p, store.Library{}, store.PlexConnection{}, huma.Error404NotFound("no such library")
	}
	if err != nil {
		return p, store.Library{}, store.PlexConnection{}, internalError(ctx, d, "get library", err)
	}
	conn, err := entitled(ctx, d, p, lib.ConnectionID)
	if err != nil {
		return p, store.Library{}, store.PlexConnection{}, err
	}
	return p, lib, conn, nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
