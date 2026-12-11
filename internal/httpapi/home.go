package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type homeLibrary struct {
	Library
	Index           homeIndex          `json:"index"`
	LastCategorize  *homeCategorizeRun `json:"lastCategorize,omitempty" doc:"The latest finished auto-categorization, absent when none has finished"`
	Jobs            []events.Job       `json:"jobs" doc:"Queued or running jobs for the library: a sync of its server, indexing, categorization; oldest first"`
	StagedProposals int64              `json:"stagedProposals" doc:"Proposals waiting for review; collection proposals count only for the server owner"`
	// The schedule is per server, so these follow the latest finished sync
	// of the library's server.
	SyncedAutomatically bool       `json:"syncedAutomatically,omitempty" doc:"Whether the sync schedule queued the latest finished sync of the library's server"`
	NextSyncAt          *time.Time `json:"nextSyncAt,omitempty" doc:"When the sync schedule next syncs the library's server; absent when the schedule is off or no sync has finished"`
}

type homeIndex struct {
	State         string `json:"state" enum:"none,building,ready,failed" doc:"As getLibraryIndex reports it"`
	ItemsEmbedded int    `json:"itemsEmbedded"`
	ItemsTotal    int    `json:"itemsTotal"`
}

type homeCategorizeRun struct {
	JobID      string    `json:"jobId"`
	Status     string    `json:"status" enum:"succeeded,failed"`
	FinishedAt time.Time `json:"finishedAt"`
	Trigger    string    `json:"trigger,omitempty" enum:"manual,schedule" doc:"schedule when a sync queued the run, manual when a person started it"`
}

type homeOutput struct {
	Body struct {
		Libraries       []homeLibrary  `json:"libraries" doc:"The user's synced libraries, by title"`
		StagedProposals int64          `json:"stagedProposals" doc:"Proposals waiting for review in all libraries, for the Review badge"`
		AutoAdded       []autoAddition `json:"autoAdded" doc:"The latest films auto-apply rules added to collections and nobody undid, newest first; only on servers Plex last reported the user owns"`
	}
}

// registerHome adds the home summary: everything Home and the Review badge
// show, in one request and a fixed number of queries.
func registerHome(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getHome",
		Method:      http.MethodGet,
		Path:        "/api/v1/home",
		Summary:     "Each library's status and the count of proposals waiting for review",
		Description: "Collection proposals count only on a server Plex last reported the user owns; " +
			"opening the review list checks again with Plex.",
		Tags:   []string{"libraries"},
		Errors: []int{http.StatusUnauthorized},
	}, d.getHome)
}

// getHome serves GET /api/v1/home.
func (d Deps) getHome(ctx context.Context, _ *struct{}) (*homeOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	h, err := p.Tenant.Home(ctx, index.JobType, categorize.JobType, catalog.SyncJobType)
	if err != nil {
		return nil, internalError(ctx, d, "home summary", err)
	}
	var interval time.Duration
	if d.SyncInterval != nil {
		if interval, err = d.SyncInterval(ctx); err != nil {
			return nil, internalError(ctx, d, "home sync interval", err)
		}
	}
	return homeSummary(h, interval), nil
}

// homeSummary shapes what the store read for the browser; syncInterval is
// the sync schedule's, 0 when it is off.
func homeSummary(h store.Home, syncInterval time.Duration) *homeOutput {
	names := make(map[string]string, len(h.Connections))
	owned := make(map[string]bool, len(h.Connections))
	for _, c := range h.Connections {
		names[c.ID] = c.Name
		owned[c.ID] = c.Role == store.PlexRoleOwner
	}
	ownedLibrary := map[string]bool{}
	for _, l := range h.Libraries {
		ownedLibrary[l.ID] = owned[l.ConnectionID]
	}
	out := &homeOutput{}
	out.Body.AutoAdded = []autoAddition{}
	for _, a := range h.AutoAdded {
		if ownedLibrary[a.LibraryID] {
			out.Body.AutoAdded = append(out.Body.AutoAdded, toAutoAddition(a))
		}
	}
	out.Body.Libraries = make([]homeLibrary, 0, len(h.Libraries))
	for _, l := range h.Libraries {
		lib := homeLibraryOf(h, l, names[l.ConnectionID], syncInterval)
		out.Body.Libraries = append(out.Body.Libraries, lib)
		out.Body.StagedProposals += lib.StagedProposals
	}
	return out
}

// homeLibraryOf summarises library l of h, on the server named server: its
// queued and running jobs, its last sync and categorization, and its
// semantic index.
func homeLibraryOf(h store.Home, l store.LibrarySummary, server string, syncInterval time.Duration) homeLibrary {
	lib := homeLibrary{Jobs: []events.Job{}, StagedProposals: h.Staged[l.ID]}
	syncing := false
	var activeIndex *store.JobRun
	for i, j := range h.ActiveJobs {
		sync := j.Type == catalog.SyncJobType && bytes.Equal(j.Payload, []byte(l.ConnectionID))
		if !sync && !bytes.Equal(j.Payload, []byte(l.ID)) {
			continue
		}
		syncing = syncing || sync
		if j.Type == index.JobType && activeIndex == nil {
			activeIndex = &h.ActiveJobs[i]
		}
		lib.Jobs = append(lib.Jobs, jobJSON(j))
	}
	lib.Library = toLibrary(l, server, syncing)
	latestIndex := lib.addFinished(h.LastFinished, l, syncInterval)
	if activeIndex != nil {
		latestIndex = activeIndex
	}
	lib.Index = libraryIndex(h.Indexes, l.ID, latestIndex)
	return lib
}

// addFinished records l's last sync and categorization from finished, the
// latest finished job of each type and payload, and returns l's latest
// finished index job, or nil.
func (lib *homeLibrary) addFinished(finished []store.JobRun, l store.LibrarySummary, syncInterval time.Duration) *store.JobRun {
	var latestIndex *store.JobRun
	for i, j := range finished {
		if j.Type == catalog.SyncJobType && bytes.Equal(j.Payload, []byte(l.ConnectionID)) {
			lib.SyncedAutomatically = j.Scheduled
			if next := catalog.NextSync(j.FinishedAt, syncInterval); !next.IsZero() {
				lib.NextSyncAt = &next
			}
			continue
		}
		if !bytes.Equal(j.Payload, []byte(l.ID)) {
			continue
		}
		switch j.Type {
		case index.JobType:
			if latestIndex == nil {
				latestIndex = &finished[i]
			}
		case categorize.JobType:
			lib.LastCategorize = &homeCategorizeRun{JobID: j.ID, Status: string(j.Status), FinishedAt: j.FinishedAt, Trigger: events.TriggerOf(j.Scheduled)}
		}
	}
	return latestIndex
}

// libraryIndex is the state of library libraryID's semantic index, from its
// ready and building indexes among indexes and its latest index job.
func libraryIndex(indexes []store.EmbeddingIndex, libraryID string, latestJob *store.JobRun) homeIndex {
	var ready, building *store.EmbeddingIndex
	for i, x := range indexes {
		switch {
		case x.LibraryID != libraryID:
		case x.State == store.EmbeddingIndexReady:
			ready = &indexes[i]
		case x.State == store.EmbeddingIndexBuilding:
			building = &indexes[i]
		}
	}
	st := index.Progress(ready, building, latestJob)
	return homeIndex{State: st.State, ItemsEmbedded: st.ItemsEmbedded, ItemsTotal: st.ItemsTotal}
}
