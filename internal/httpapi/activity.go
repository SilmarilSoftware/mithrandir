package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// activityFilm is a film as it was when a change added or removed it.
type activityFilm struct {
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
}

// activityEntry is one change Mithrandir made to a collection or playlist.
type activityEntry struct {
	ID   string `json:"id"`
	Kind string `json:"kind" enum:"created,added,auto_added,edited,synced_to_plex,synced_from_plex,adopted,deleted,auto_apply_on,auto_apply_off" doc:"created: a proposal made it in Plex. added: a proposal added films. auto_added: its auto-apply rule added a new film. edited: the person changed its films. synced_to_plex: Sync to Plex put Mithrandir's films back in Plex. synced_from_plex: Sync from Plex recorded what Plex holds. adopted: Mithrandir started managing it. deleted: it was deleted from Plex. auto_apply_on, auto_apply_off: its auto-apply rule turned on or off"`
	// The person asked for every change except those Automatic marks.
	Automatic    bool           `json:"automatic" doc:"Whether Mithrandir did it on its own: an auto-apply rule added a film or turned itself off"`
	Reason       string         `json:"reason,omitempty" enum:"drifted,missing,lost_access" doc:"Why an auto-apply rule turned itself off: the collection changed in Plex, went missing from Plex, or Plex no longer lets the person change it"`
	Target       string         `json:"target" enum:"collection,playlist"`
	Title        string         `json:"title" doc:"The collection's or playlist's title then"`
	OutputID     string         `json:"outputId,omitempty" doc:"The collection or playlist, while Mithrandir still manages it"`
	LibraryID    string         `json:"libraryId"`
	Added        int            `json:"added" doc:"How many films the change added"`
	Removed      int            `json:"removed" doc:"How many films the change removed"`
	AddedFilms   []activityFilm `json:"addedFilms" doc:"Up to 50 of the films it added, by name, in order"`
	RemovedFilms []activityFilm `json:"removedFilms" doc:"Up to 50 of the films it removed"`
	// Undo is offered where Home offers it: an auto addition nobody undid,
	// in a collection still managed on a server the person owns.
	AutoAdditionID string    `json:"autoAdditionId,omitempty" doc:"For an auto_added change that can still be undone, the addition to pass to undoAutoAddition"`
	Undone         bool      `json:"undone,omitempty" doc:"Whether someone undid this auto addition"`
	At             time.Time `json:"at"`
}

type listActivityInput struct {
	Cursor string `query:"cursor" maxLength:"128" doc:"The next value of the page before, for older changes"`
	Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"50"`
}

type listActivityOutput struct {
	Body struct {
		Entries []activityEntry `json:"entries" doc:"Newest first"`
		Next    string          `json:"next,omitempty" doc:"Pass as cursor for the next, older page; absent on the last"`
	}
}

// registerActivity adds the Activity page's list of changes.
func registerActivity(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listActivity",
		Method:      http.MethodGet,
		Path:        "/api/v1/activity",
		Summary:     "Every change Mithrandir made to the user's collections and playlists, in Plex or in its record of them, newest first",
		Description: "Collection changes are listed only on a server Plex last reported the user owns, as listAllOutputs lists collections. " +
			"Changes are kept as long as Settings › Usage keeps usage history.",
		Tags:   []string{"outputs"},
		Errors: []int{http.StatusUnauthorized, http.StatusUnprocessableEntity},
	}, d.listActivity)
}

// listActivity serves GET /api/v1/activity.
func (d Deps) listActivity(ctx context.Context, in *listActivityInput) (*listActivityOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	at, id, err := parseActivityCursor(in.Cursor)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("cursor: " + err.Error())
	}
	libs, err := reachableLibraries(ctx, d, p, "")
	if err != nil {
		return nil, err
	}
	owner := make(map[string]bool, len(libs))
	for _, rl := range libs {
		owner[rl.lib.ID] = rl.conn.Role == store.PlexRoleOwner
	}
	list, err := p.Tenant.Activity(ctx, at, id, in.Limit)
	if err != nil {
		return nil, internalError(ctx, d, "list activity", err)
	}
	out := &listActivityOutput{}
	out.Body.Entries = []activityEntry{}
	for _, a := range list {
		isOwner, live := owner[a.LibraryID]
		if !live || (a.Target == string(proposals.TargetCollection) && !isOwner) {
			continue
		}
		out.Body.Entries = append(out.Body.Entries, toActivityEntry(a))
	}
	if len(list) == in.Limit {
		last := list[len(list)-1]
		out.Body.Next = fmt.Sprintf("%d.%s", last.At.UnixMilli(), last.ID)
	}
	return out, nil
}

func toActivityEntry(a store.Activity) activityEntry {
	films := func(fs []store.Film) []activityFilm {
		out := make([]activityFilm, 0, len(fs))
		for _, f := range fs {
			out = append(out, activityFilm(f))
		}
		return out
	}
	e := activityEntry{
		ID: a.ID, Kind: a.Kind, Automatic: a.Automatic, Reason: a.Reason, Target: a.Target, Title: a.Title,
		OutputID: a.OutputID, LibraryID: a.LibraryID, Added: a.Added, Removed: a.Removed,
		AddedFilms: films(a.Films.Added), RemovedFilms: films(a.Films.Removed), Undone: a.Undone, At: a.At,
	}
	if a.Undoable {
		e.AutoAdditionID = a.AutoAdditionID
	}
	return e
}

// parseActivityCursor reads a next value, "<unix ms>.<entry id>"; an empty
// one starts at the newest change.
func parseActivityCursor(cursor string) (time.Time, string, error) {
	if cursor == "" {
		return time.Time{}, "", nil
	}
	ms, id, ok := strings.Cut(cursor, ".")
	n, err := strconv.ParseInt(ms, 10, 64)
	if !ok || err != nil || n < 0 || id == "" {
		return time.Time{}, "", fmt.Errorf("%q is not a next value from this list", cursor)
	}
	return time.UnixMilli(n).UTC(), id, nil
}
