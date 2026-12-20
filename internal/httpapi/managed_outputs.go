package httpapi

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// OutputSummary is a managed collection or playlist without its items. It
// is exported only so that Huma documents the fields outputDetail adds.
type OutputSummary struct {
	ID           string       `json:"id"`
	LibraryID    string       `json:"libraryId"`
	Kind         string       `json:"kind" enum:"collection,playlist"`
	Title        string       `json:"title"`
	ItemCount    int          `json:"itemCount" doc:"How many films Mithrandir recorded for it that are still in the library"`
	Posters      []posterItem `json:"posters" doc:"Its first four films, in order, for a poster stack"`
	LastSyncedAt *time.Time   `json:"lastSyncedAt" doc:"When Mithrandir last wrote it to Plex, or null"`
	CreatedAt    time.Time    `json:"createdAt"`
	PlexURL      string       `json:"plexUrl" format:"uri" doc:"Where to open it in Plex Web"`
	AutoApply    bool         `json:"autoApply" doc:"Whether new films that fit are added to this collection automatically; always false for a playlist"`
}

type outputDetail struct {
	OutputSummary
	LibraryTitle string        `json:"libraryTitle" doc:"The name of the library it belongs to"`
	MediaType    string        `json:"mediaType" example:"movie" doc:"Its library's media type: movie, or show for a TV library"`
	ProposalID   string        `json:"proposalId,omitempty" doc:"The proposal it was last written from"`
	Items        []itemSummary `json:"items" doc:"The films Mithrandir recorded for it, in order"`
	Drift        outputDrift   `json:"drift" doc:"How Plex compares with the recorded films, as of the library's last sync"`
	// AutoApplySetAt is null while the rule is off.
	AutoApplySetAt *time.Time `json:"autoApplySetAt" doc:"When the auto-apply rule was turned on, or null"`
	// AutoApplyOff is set when the rule turned itself off.
	AutoApplyOff *autoApplyOff `json:"autoApplyOff,omitempty" doc:"Why and when the auto-apply rule last turned itself off; absent when a person turned it off or it was never on"`
}

type autoApplyOff struct {
	Reason string    `json:"reason" enum:"deleted,drifted,missing,lost_access" doc:"drifted or missing when a sync found it changed in or gone from Plex; lost_access when Plex stopped letting you write it"`
	At     time.Time `json:"at"`
}

type outputDrift struct {
	Status string `json:"status" enum:"unknown,in_sync,drifted,missing" doc:"unknown until a sync reads it after Mithrandir's last write; missing when the last sync did not find it in Plex"`
	// CheckedAt is null when the library never finished a sync.
	CheckedAt  *time.Time    `json:"checkedAt" doc:"When the library's last sync read Plex, or null"`
	InPlexOnly []itemSummary `json:"inPlexOnly" doc:"Films Plex holds that Mithrandir did not record"`
	NotInPlex  []itemSummary `json:"notInPlex" doc:"Recorded films Plex does not hold"`
}

type listOutputsOutput struct {
	Body struct {
		Outputs []OutputSummary `json:"outputs" doc:"By title as Plex sorts it (case and a leading The, A or An ignored)"`
	}
}

type outputIDInput struct {
	ID string `path:"id" maxLength:"64"`
}

type outputOutput struct {
	Body outputDetail
}

// registerOutputs adds reading managed outputs: a library's list and one
// output's detail. Every route checks fresh access to the library's server;
// collections exist only for a user Plex currently reports as the server
// owner, and are 404 for anyone else, like a foreign output.
func registerOutputs(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listLibraryOutputs",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries/{id}/outputs",
		Summary:     "The collections and playlists Mithrandir manages for the user in a library",
		Description: "The server owner sees collections and their own playlists; a shared user sees their playlists.",
		Tags:        []string{"outputs"},
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, d.listLibraryOutputs)

	huma.Register(api, huma.Operation{
		OperationID: "getOutput",
		Method:      http.MethodGet,
		Path:        "/api/v1/outputs/{id}",
		Summary:     "One managed collection or playlist, with its films and how Plex has drifted from them",
		Tags:        []string{"outputs"},
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, d.getOutput)
}

// listLibraryOutputs serves GET /api/v1/libraries/{id}/outputs.
func (d Deps) listLibraryOutputs(ctx context.Context, in *libraryIDInput) (*listOutputsOutput, error) {
	p, conn, err := libraryAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	list, err := p.Tenant.LibraryManagedOutputs(ctx, in.ID)
	if err != nil {
		return nil, internalError(ctx, d, "list managed outputs", err)
	}
	out := &listOutputsOutput{}
	out.Body.Outputs = make([]OutputSummary, 0, len(list))
	for _, o := range list {
		if !outputVisible(o, conn) {
			continue
		}
		items, err := p.Tenant.ManagedOutputItems(ctx, o.ID)
		if err != nil {
			return nil, internalError(ctx, d, "list managed output items", err)
		}
		out.Body.Outputs = append(out.Body.Outputs, toOutputSummary(o, conn, items))
	}
	slices.SortFunc(out.Body.Outputs, func(a, b OutputSummary) int {
		return cmp.Or(compareTitles(a.Title, b.Title), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// getOutput serves GET /api/v1/outputs/{id}.
func (d Deps) getOutput(ctx context.Context, in *outputIDInput) (*outputOutput, error) {
	p, o, conn, err := outputAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	detail, err := outputDetailOf(ctx, p.Tenant, o, conn)
	if err != nil {
		return nil, internalError(ctx, d, "managed output detail", err)
	}
	return &outputOutput{Body: detail}, nil
}

type updateOutputInput struct {
	ID   string `path:"id" maxLength:"64"`
	Body struct {
		ItemIDs []string `json:"itemIds" minItems:"1" maxItems:"1000" doc:"The full new film list, in order; films come from the library's catalog search. Repeats are dropped"`
	}
}

type updateOutputOutput struct {
	Body struct {
		Job events.Job `json:"job"`
	}
}

// registerOutputUpdate adds editing a managed output's films. The route
// saves the edit and queues the output.update job; the job writes to Plex.
func registerOutputUpdate(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID:   "updateOutputItems",
		Method:        http.MethodPut,
		Path:          "/api/v1/outputs/{id}/items",
		Summary:       "Replace a managed collection's or playlist's films: queue the job that adds and removes only the difference in Plex",
		Description:   "The recorded films change only when the job succeeds. 409 while an update or delete of the output is queued or running.",
		Tags:          []string{"outputs"},
		DefaultStatus: http.StatusAccepted,
		Errors: []int{
			http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict,
			http.StatusUnprocessableEntity, http.StatusBadGateway,
		},
	}, d.updateOutputItems)
}

// updateOutputItems serves PUT /api/v1/outputs/{id}/items.
func (d Deps) updateOutputItems(ctx context.Context, in *updateOutputInput) (*updateOutputOutput, error) {
	p, o, _, err := outputAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	run, err := d.Outputs.StartUpdate(ctx, p.Tenant, o.ID, dedupe(in.Body.ItemIDs))
	switch {
	case errors.Is(err, outputs.ErrUpdateRunning):
		return nil, huma.Error409Conflict("an update of this collection or playlist is already running; wait for it to finish")
	case errors.Is(err, outputs.ErrDeleteRunning):
		return nil, huma.Error409Conflict("this collection or playlist is being deleted")
	case errors.Is(err, store.ErrUnknownItem):
		return nil, huma.Error422UnprocessableEntity("a title is not in this library")
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such collection or playlist")
	case err != nil:
		return nil, internalError(ctx, d, "start output update", err)
	}
	out := &updateOutputOutput{}
	out.Body.Job = jobJSON(run)
	return out, nil
}

type deleteOutputOutput struct {
	Body struct {
		Job     events.Job `json:"job"`
		Started bool       `json:"started" doc:"False when a delete of this output was already queued or running; job is that one"`
	}
}

// registerOutputDelete adds deleting a managed output from Plex. The route
// queues the output.delete job; the job reads the target back, refuses
// anything that is not the recorded collection or playlist, deletes it and
// marks the output deleted.
func registerOutputDelete(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID:   "deleteOutput",
		Method:        http.MethodDelete,
		Path:          "/api/v1/outputs/{id}",
		Summary:       "Delete a managed collection or playlist from Plex: queue the job that deletes it",
		Description:   "The films in it stay in the library. The output disappears from Mithrandir once the job succeeds. 409 while an update of the output is queued or running.",
		Tags:          []string{"outputs"},
		DefaultStatus: http.StatusAccepted,
		Errors: []int{
			http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusBadGateway,
		},
	}, d.deleteOutput)
}

// deleteOutput serves DELETE /api/v1/outputs/{id}.
func (d Deps) deleteOutput(ctx context.Context, in *outputIDInput) (*deleteOutputOutput, error) {
	p, o, _, err := outputAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	run, started, err := d.Outputs.StartDelete(ctx, p.Tenant, o.ID)
	switch {
	case errors.Is(err, outputs.ErrUpdateRunning):
		return nil, huma.Error409Conflict("an update of this collection or playlist is running; wait for it to finish")
	case err != nil:
		return nil, internalError(ctx, d, "start output delete", err)
	}
	out := &deleteOutputOutput{}
	out.Body.Job, out.Body.Started = jobJSON(run), started
	return out, nil
}

type syncOutputOutput struct {
	Body struct {
		Job     events.Job `json:"job"`
		Started bool       `json:"started" doc:"False when a sync of this output in the same direction was already queued or running; job is that one"`
	}
}

// registerOutputResync adds Sync to Plex for a managed output: the route
// queues the output.resync job, which makes Plex match the recorded films.
func registerOutputResync(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID:   "resyncOutput",
		Method:        http.MethodPost,
		Path:          "/api/v1/outputs/{id}/resync",
		Summary:       "Sync to Plex: queue the job that adds and removes films in Plex until the collection or playlist matches Mithrandir's",
		Description:   "409 while an update, delete or sync from Plex of the output is queued or running.",
		Tags:          []string{"outputs"},
		DefaultStatus: http.StatusAccepted,
		Errors: []int{
			http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusBadGateway,
		},
	}, func(ctx context.Context, in *outputIDInput) (*syncOutputOutput, error) {
		return d.syncOutput(ctx, in, "start output re-sync", d.Outputs.StartResync)
	})
}

// registerOutputPull adds Sync from Plex for a managed output: the route
// queues the output.pull job, which records the films Plex holds in it now.
func registerOutputPull(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID:   "pullOutput",
		Method:        http.MethodPost,
		Path:          "/api/v1/outputs/{id}/pull",
		Summary:       "Sync from Plex: queue the job that records the films the collection or playlist holds in Plex now as Mithrandir's",
		Description:   "Nothing is written to Plex. 409 while an update, delete or sync to Plex of the output is queued or running.",
		Tags:          []string{"outputs"},
		DefaultStatus: http.StatusAccepted,
		Errors: []int{
			http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusBadGateway,
		},
	}, func(ctx context.Context, in *outputIDInput) (*syncOutputOutput, error) {
		return d.syncOutput(ctx, in, "start output sync from Plex", d.Outputs.StartPull)
	})
}

// syncOutput serves POST /api/v1/outputs/{id}/resync and /pull: start
// queues the job for one direction.
func (d Deps) syncOutput(ctx context.Context, in *outputIDInput, what string,
	start func(context.Context, *store.Tenant, string) (store.JobRun, bool, error),
) (*syncOutputOutput, error) {
	p, o, _, err := outputAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	run, started, err := start(ctx, p.Tenant, o.ID)
	switch {
	case errors.Is(err, outputs.ErrUpdateRunning):
		return nil, huma.Error409Conflict("an update of this collection or playlist is running; wait for it to finish")
	case errors.Is(err, outputs.ErrDeleteRunning):
		return nil, huma.Error409Conflict("this collection or playlist is being deleted")
	case errors.Is(err, outputs.ErrResyncRunning):
		return nil, huma.Error409Conflict("a sync to Plex of this collection or playlist is running; wait for it to finish")
	case errors.Is(err, outputs.ErrPullRunning):
		return nil, huma.Error409Conflict("a sync from Plex of this collection or playlist is running; wait for it to finish")
	case err != nil:
		return nil, internalError(ctx, d, what, err)
	}
	out := &syncOutputOutput{}
	out.Body.Job, out.Body.Started = jobJSON(run), started
	return out, nil
}

// outputAccess returns one of the user's managed outputs and its server
// connection if they may see it: their access to the library's server is
// fresh, the library is not gone, and a collection needs Plex to report
// them as the server owner. Anything else is 404.
func outputAccess(ctx context.Context, d Deps, id string) (auth.Principal, store.ManagedOutput, store.PlexConnection, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return p, store.ManagedOutput{}, store.PlexConnection{}, huma.Error401Unauthorized("sign in to continue")
	}
	o, err := p.Tenant.ManagedOutput(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return p, o, store.PlexConnection{}, huma.Error404NotFound("no such collection or playlist")
	}
	if err != nil {
		return p, o, store.PlexConnection{}, internalError(ctx, d, "get managed output", err)
	}
	_, conn, err := libraryAccess(ctx, d, o.LibraryID)
	if err != nil {
		return p, o, conn, err
	}
	if !outputVisible(o, conn) {
		return p, o, conn, huma.Error404NotFound("no such collection or playlist")
	}
	return p, o, conn, nil
}

// outputVisible reports whether the user may see an output on this server:
// collections are for the server owner only.
func outputVisible(o store.ManagedOutput, conn store.PlexConnection) bool {
	return o.Kind != string(proposals.TargetCollection) || conn.Role == store.PlexRoleOwner
}

func toOutputSummary(o store.ManagedOutput, conn store.PlexConnection, items []store.ProposalItem) OutputSummary {
	s := OutputSummary{
		ID: o.ID, LibraryID: o.LibraryID, Kind: o.Kind, Title: o.Title, ItemCount: len(items),
		Posters: make([]posterItem, 0, min(len(items), 4)), CreatedAt: o.CreatedAt,
		PlexURL: plexWebURL(conn.MachineIdentifier, o.Kind, o.RatingKey),
	}
	for _, it := range items[:min(len(items), 4)] {
		s.Posters = append(s.Posters, posterItem{ID: it.ID, Title: it.Title})
	}
	if !o.LastSyncedAt.IsZero() {
		s.LastSyncedAt = &o.LastSyncedAt
	}
	s.AutoApply = o.AutoApply
	return s
}

// outputDetailOf gathers an output's recorded films and compares them with
// the library's mirror of Plex: its collections, or the user's own
// playlists.
func outputDetailOf(ctx context.Context, tn *store.Tenant, o store.ManagedOutput, conn store.PlexConnection) (outputDetail, error) {
	items, err := tn.ManagedOutputItems(ctx, o.ID)
	if err != nil {
		return outputDetail{}, err
	}
	lib, err := tn.Library(ctx, o.LibraryID)
	if err != nil {
		return outputDetail{}, err
	}
	var mirror outputs.Mirror
	var mirrored []store.ProposalItem
	if o.Kind == string(proposals.TargetCollection) {
		mirrored, mirror.Found, err = tn.MirroredCollectionItems(ctx, o.LibraryID, o.RatingKey)
	} else {
		mirrored, mirror.Found, err = tn.MirroredPlaylistItems(ctx, o.LibraryID, o.RatingKey)
	}
	if err != nil {
		return outputDetail{}, err
	}
	mirror.SyncStarted, mirror.ItemIDs = lib.SyncStartedAt, itemIDs(mirrored)
	drift := outputs.ComputeDrift(itemIDs(items), o.LastSyncedAt, mirror)

	d := outputDetail{
		OutputSummary: toOutputSummary(o, conn, items),
		LibraryTitle:  lib.Title,
		MediaType:     lib.MediaType,
		ProposalID:    o.LastProposalID,
		Items:         summaries(items),
		Drift: outputDrift{
			Status:     string(drift.Status),
			InPlexOnly: pick(mirrored, drift.InPlexOnly),
			NotInPlex:  pick(items, drift.RecordedOnly),
		},
	}
	if !lib.SyncedAt.IsZero() {
		d.Drift.CheckedAt = &lib.SyncedAt
	}
	if o.AutoApply {
		d.AutoApplySetAt = &o.AutoApplySetAt
	}
	if !o.AutoApply && o.AutoApplyOffReason != "" {
		d.AutoApplyOff = &autoApplyOff{Reason: o.AutoApplyOffReason, At: o.AutoApplyOffAt}
	}
	return d, nil
}

func itemIDs(items []store.ProposalItem) []string {
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return ids
}

func summaries(items []store.ProposalItem) []itemSummary {
	out := make([]itemSummary, 0, len(items))
	for _, it := range items {
		out = append(out, itemSummary{ID: it.ID, Title: it.Title, Year: it.Year})
	}
	return out
}

// pick returns the items with the given IDs, in the order of ids.
func pick(items []store.ProposalItem, ids []string) []itemSummary {
	byID := make(map[string]store.ProposalItem, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}
	out := make([]itemSummary, 0, len(ids))
	for _, id := range ids {
		if it, ok := byID[id]; ok {
			out = append(out, itemSummary{ID: it.ID, Title: it.Title, Year: it.Year})
		}
	}
	return out
}
