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

type library struct {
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
		Libraries []library    `json:"libraries"`
		Syncs     []activeSync `json:"syncs" doc:"Queued or running syncs, one per connection at most"`
	}
}

type itemSummary struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Year  int    `json:"year" doc:"Release year, or 0 when unknown"`
}

type itemsInput struct {
	ID     string `path:"id" maxLength:"64"`
	Query  string `query:"q" maxLength:"200" doc:"Only items whose title contains this, ignoring case"`
	Offset int    `query:"offset" minimum:"0" default:"0"`
	Limit  int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

type itemsOutput struct {
	Body struct {
		Items  []itemSummary `json:"items"`
		Total  int64         `json:"total" doc:"Items matching the query in all"`
		Offset int           `json:"offset"`
		Limit  int           `json:"limit"`
	}
}

type itemInput struct {
	LibraryID string `path:"id" maxLength:"64"`
	ItemID    string `path:"itemId" maxLength:"64"`
}

type itemDetail struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Year        int      `json:"year" doc:"Release year, or 0 when unknown"`
	LibraryID   string   `json:"libraryId"`
	RatingKey   string   `json:"ratingKey" doc:"The item's key on its Plex server"`
	GUIDs       []string `json:"guids" doc:"External IDs, such as imdb://tt0013442"`
	Directors   []string `json:"directors"`
	Genres      []string `json:"genres"`
	Cast        []string `json:"cast"`
	Collections []string `json:"collections" doc:"Titles of the Plex collections the item is in"`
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
	}, func(ctx context.Context, _ *struct{}) (*librariesOutput, error) {
		p, ok := auth.PrincipalFrom(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("sign in to continue")
		}
		out, err := listLibraries(ctx, p.Tenant)
		if err != nil {
			d.Logger.ErrorContext(ctx, "list libraries", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listLibraryItems",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries/{id}/items",
		Summary:     "A page of a library's items by title, optionally filtered by title",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, func(ctx context.Context, in *itemsInput) (*itemsOutput, error) {
		p, _, err := libraryAccess(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		page, err := p.Tenant.SearchItems(ctx, in.ID, in.Query, in.Offset, in.Limit)
		if err != nil {
			d.Logger.ErrorContext(ctx, "list library items", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		out := &itemsOutput{}
		out.Body.Total, out.Body.Offset, out.Body.Limit = page.Total, in.Offset, in.Limit
		out.Body.Items = make([]itemSummary, 0, len(page.Items))
		for _, it := range page.Items {
			out.Body.Items = append(out.Body.Items, itemSummary{ID: it.ID, Title: it.Title, Year: it.Year})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getLibraryItem",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries/{id}/items/{itemId}",
		Summary:     "One item of a library, with its people, genres, external IDs and collections",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, func(ctx context.Context, in *itemInput) (*itemOutput, error) {
		p, _, err := libraryAccess(ctx, d, in.LibraryID)
		if err != nil {
			return nil, err
		}
		it, err := p.Tenant.Item(ctx, in.LibraryID, in.ItemID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("no such item")
		}
		if err != nil {
			d.Logger.ErrorContext(ctx, "get library item", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		return &itemOutput{Body: itemDetail{
			ID: it.ID, Title: it.Title, Year: it.Year, LibraryID: it.LibraryID, RatingKey: it.RatingKey, GUIDs: nonNilStrings(it.GUIDs),
			Directors: nonNilStrings(it.Directors), Genres: nonNilStrings(it.Genres),
			Cast: nonNilStrings(it.Cast), Collections: nonNilStrings(it.Collections),
		}}, nil
	})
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
	out.Body.Libraries = make([]library, 0, len(libs))
	for _, l := range libs {
		syncing := slices.ContainsFunc(out.Body.Syncs, func(s activeSync) bool { return s.ConnectionID == l.ConnectionID })
		out.Body.Libraries = append(out.Body.Libraries, toLibrary(l, names[l.ConnectionID], syncing))
	}
	return out, nil
}

// toLibrary is a library for the browser; syncing is whether a sync of its
// server is queued or running.
func toLibrary(l store.LibrarySummary, serverName string, syncing bool) library {
	lib := library{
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
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return p, store.PlexConnection{}, huma.Error401Unauthorized("sign in to continue")
	}
	lib, err := p.Tenant.Library(ctx, libraryID)
	if errors.Is(err, store.ErrNotFound) {
		return p, store.PlexConnection{}, huma.Error404NotFound("no such library")
	}
	if err != nil {
		d.Logger.ErrorContext(ctx, "get library", "err", err)
		return p, store.PlexConnection{}, huma.Error500InternalServerError("")
	}
	conn, err := entitled(ctx, d, p, lib.ConnectionID)
	if err != nil {
		return p, store.PlexConnection{}, err
	}
	return p, conn, nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
