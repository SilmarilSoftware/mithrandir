package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// ProposalSummary is a proposal without its items. It is exported only so
// that Huma documents the fields it adds to proposalDetail by embedding.
type ProposalSummary struct {
	ID          string    `json:"id"`
	RunID       string    `json:"runId"`
	LibraryID   string    `json:"libraryId"`
	Type        string    `json:"type" example:"series"`
	Title       string    `json:"title"`
	Explanation string    `json:"explanation"`
	Target      string    `json:"target" enum:"collection,playlist"`
	OutputID    string    `json:"outputId,omitempty" doc:"For a proposal to add films to an existing managed collection, that collection; absent for one that creates a new collection or playlist"`
	State       string    `json:"state" enum:"staged,approved,rejected,applying,apply_pending,applied,apply_uncertain"`
	Editable    bool      `json:"editable" doc:"Whether the title and items can change: only while staged or approved"`
	ItemCount   int64     `json:"itemCount"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ProposalListItem is a row of a library's proposal list: a summary with
// what the review queue shows, its source and a poster stack.
type ProposalListItem struct {
	ProposalSummary
	Source  string       `json:"source" enum:"auto,chat,agent" doc:"Auto-categorization, a chat draft, or an agent harness over MCP"`
	Agent   string       `json:"agent,omitempty" doc:"For source agent, the name of the agent token that staged it"`
	Posters []posterItem `json:"posters" doc:"Its first four films, in order, for a poster stack"`
	// OutputTitle names the collection an addition adds to.
	OutputTitle string `json:"outputTitle,omitempty" doc:"For a proposal to add films to an existing managed collection, that collection's title while Mithrandir manages it"`
}

type posterItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type proposalDetail struct {
	ProposalSummary
	MediaType string        `json:"mediaType" example:"movie" doc:"Its library's media type: movie, or show for a TV library"`
	Items     []itemSummary `json:"items" doc:"The proposal's items, in order"`
	PlexURL   string        `json:"plexUrl,omitempty" format:"uri" doc:"Where to open the collection or playlist in Plex Web, once applied"`
	Why       proposalWhy   `json:"why" doc:"Why Mithrandir suggested this, from what the proposal holds"`
	// OutputTitle names the collection an add proposal adds to, and
	// OutputItemCount and OutputPosters show what it holds now.
	OutputTitle     string       `json:"outputTitle,omitempty" doc:"For a proposal to add films to an existing managed collection, that collection's title while Mithrandir manages it"`
	OutputItemCount int          `json:"outputItemCount,omitempty" doc:"How many films that collection holds now, as Mithrandir last recorded"`
	OutputPosters   []posterItem `json:"outputPosters,omitempty" doc:"That collection's first four films, in order, for a poster stack"`
}

// proposalWhy is the evidence behind a proposal, for the review page's
// "Why Mithrandir suggested this" box.
type proposalWhy struct {
	Type              string          `json:"type" example:"series" doc:"The kind of group: series, director, genre and so on"`
	Source            string          `json:"source" enum:"auto,chat,agent" doc:"Auto-categorization, a chat draft, or an agent harness over MCP"`
	Agent             string          `json:"agent,omitempty" doc:"For source agent, the name of the agent token that staged it"`
	Explanation       string          `json:"explanation"`
	ItemCount         int             `json:"itemCount"`
	InCollectionCount int             `json:"inCollectionCount" doc:"How many of its films are already in a Plex collection, as of the last sync"`
	Collections       []whyCollection `json:"collections" doc:"Existing Plex collections that hold some of its films, most films first; the collection this proposal created is left out"`
}

type whyCollection struct {
	Title     string `json:"title"`
	ItemCount int    `json:"itemCount" doc:"How many of the proposal's films it holds"`
}

type proposalOutput struct {
	Body proposalDetail
}

type proposalIDInput struct {
	ID string `path:"id" maxLength:"64"`
}

// ProposalListQuery is the filter and page of a proposal list. It is
// exported only so that Huma reads the parameters it adds by embedding.
type ProposalListQuery struct {
	State  string `query:"state" enum:"staged,approved,rejected,applying,apply_pending,applied,apply_uncertain" doc:"Only proposals in this state"`
	Target string `query:"target" enum:"collection,playlist" doc:"Only proposals with this target"`
	RunID  string `query:"runId" maxLength:"64" doc:"Only proposals of this run"`
	Offset int    `query:"offset" minimum:"0" default:"0"`
	Limit  int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

type listProposalsInput struct {
	LibraryID string `path:"id" maxLength:"64"`
	ProposalListQuery
}

type listProposalsOutput struct {
	Body struct {
		Proposals []ProposalListItem `json:"proposals" doc:"Newest first"`
		Offset    int                `json:"offset"`
		Limit     int                `json:"limit"`
	}
}

type listAllProposalsInput struct {
	Library string `query:"library" maxLength:"64" doc:"Only proposals of this library"`
	ProposalListQuery
}

// LibraryProposalItem is a row of the list across libraries: a library's
// row with its library's title.
type LibraryProposalItem struct {
	ProposalListItem
	LibraryTitle string `json:"libraryTitle"`
	MediaType    string `json:"mediaType" example:"movie" doc:"Its library's media type: movie, or show for a TV library"`
}

type listAllProposalsOutput struct {
	Body struct {
		Proposals []LibraryProposalItem `json:"proposals" doc:"Newest first, from every library"`
		Offset    int                   `json:"offset"`
		Limit     int                   `json:"limit"`
	}
}

type proposalRunOutput struct {
	Body struct {
		ID        string            `json:"id"`
		LibraryID string            `json:"libraryId"`
		Source    string            `json:"source" enum:"auto,chat,agent"`
		Agent     string            `json:"agent,omitempty" doc:"For source agent, the name of the agent token that staged it"`
		CreatedAt time.Time         `json:"createdAt"`
		Proposals []ProposalSummary `json:"proposals" doc:"Oldest first"`
	}
}

type editProposalInput struct {
	ID   string `path:"id" maxLength:"64"`
	Body struct {
		Title       *string  `json:"title,omitempty" minLength:"1" maxLength:"200" doc:"A new title"`
		Explanation *string  `json:"explanation,omitempty" maxLength:"1000" doc:"A new description; empty clears it"`
		ItemIDs     []string `json:"itemIds,omitempty" minItems:"1" maxItems:"1000" doc:"The full new item list, in order; items come from the library's catalog search. Repeats are dropped"`
	}
}

type setProposalStateInput struct {
	ID   string `path:"id" maxLength:"64"`
	Body struct {
		State string `json:"state" enum:"approved,rejected,staged" doc:"approved to approve, rejected to reject, staged to re-stage"`
	}
}

// registerProposals adds proposal review: list, inspect, edit, approve,
// reject and re-stage. Every route checks the user's access to the
// library's server; collection proposals exist only for a user Plex
// currently reports as the server owner, and are 404 for anyone else.
func registerProposals(api huma.API, d Deps) {
	tags := []string{"proposals"}
	errs := []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway}
	huma.Register(api, huma.Operation{
		OperationID: "listProposals",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries/{id}/proposals",
		Summary:     "A page of a library's proposals, optionally filtered by state, target or run",
		Tags:        tags,
		Errors:      errs,
	}, d.listProposals)

	huma.Register(api, huma.Operation{
		OperationID: "listAllProposals",
		Method:      http.MethodGet,
		Path:        "/api/v1/proposals",
		Summary:     "A page of the proposals of every library, optionally narrowed to one library, state, target or run",
		Description: "Collection proposals are listed only on a server Plex last reported the user owns, " +
			"as getHome counts them; naming a library checks again with Plex, as listProposals does.",
		Tags:   tags,
		Errors: errs,
	}, d.listAllProposals)

	huma.Register(api, huma.Operation{
		OperationID: "getProposalRun",
		Method:      http.MethodGet,
		Path:        "/api/v1/proposal-runs/{id}",
		Summary:     "One proposal run with its proposals",
		Tags:        tags,
		Errors:      errs,
	}, d.getProposalRun)

	huma.Register(api, huma.Operation{
		OperationID: "getProposal",
		Method:      http.MethodGet,
		Path:        "/api/v1/proposals/{id}",
		Summary:     "One proposal with its items",
		Tags:        tags,
		Errors:      errs,
	}, d.getProposal)

	huma.Register(api, huma.Operation{
		OperationID: "editProposal",
		Method:      http.MethodPatch,
		Path:        "/api/v1/proposals/{id}",
		Summary:     "Rename a proposal, change its description or replace its items, while it is staged or approved",
		Tags:        tags,
		Errors:      append(errs, http.StatusConflict, http.StatusUnprocessableEntity),
	}, d.editProposal)

	huma.Register(api, huma.Operation{
		OperationID: "setProposalState",
		Method:      http.MethodPost,
		Path:        "/api/v1/proposals/{id}/state",
		Summary:     "Approve, reject or re-stage a proposal",
		Tags:        tags,
		Errors:      append(errs, http.StatusConflict),
	}, d.setProposalState)
}

// listProposals serves GET /api/v1/libraries/{id}/proposals.
func (d Deps) listProposals(ctx context.Context, in *listProposalsInput) (*listProposalsOutput, error) {
	p, conn, err := libraryAccess(ctx, d, in.LibraryID)
	if err != nil {
		return nil, err
	}
	out := &listProposalsOutput{}
	out.Body.Offset, out.Body.Limit = in.Offset, in.Limit
	out.Body.Proposals = []ProposalListItem{}
	// Only the server owner sees collection proposals.
	target := in.Target
	if conn.Role != store.PlexRoleOwner {
		if target == string(proposals.TargetCollection) {
			return out, nil
		}
		target = string(proposals.TargetPlaylist)
	}
	list, err := p.Tenant.LibraryProposals(ctx, in.LibraryID, store.ProposalFilter{
		State: in.State, Target: target, RunID: in.RunID, Offset: in.Offset, Limit: in.Limit,
	})
	if err != nil {
		return nil, internalError(ctx, d, "list proposals", err)
	}
	for _, s := range list {
		out.Body.Proposals = append(out.Body.Proposals, toProposalListItem(s, in.LibraryID))
	}
	return out, nil
}

// listAllProposals serves GET /api/v1/proposals.
func (d Deps) listAllProposals(ctx context.Context, in *listAllProposalsInput) (*listAllProposalsOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	out := &listAllProposalsOutput{}
	out.Body.Offset, out.Body.Limit = in.Offset, in.Limit
	out.Body.Proposals = []LibraryProposalItem{}
	target := in.Target
	if in.Library != "" {
		_, conn, err := libraryAccess(ctx, d, in.Library)
		if err != nil {
			return nil, err
		}
		if conn.Role != store.PlexRoleOwner {
			if target == string(proposals.TargetCollection) {
				return out, nil
			}
			target = string(proposals.TargetPlaylist)
		}
	}
	list, err := p.Tenant.AllProposals(ctx, in.Library, store.ProposalFilter{
		State: in.State, Target: target, RunID: in.RunID, Offset: in.Offset, Limit: in.Limit,
	})
	if err != nil {
		return nil, internalError(ctx, d, "list all proposals", err)
	}
	for _, s := range list {
		out.Body.Proposals = append(out.Body.Proposals, LibraryProposalItem{
			ProposalListItem: toProposalListItem(s.ProposalSummary, s.LibraryID),
			LibraryTitle:     s.LibraryTitle,
			MediaType:        s.LibraryMediaType,
		})
	}
	return out, nil
}

// getProposalRun serves GET /api/v1/proposal-runs/{id}.
func (d Deps) getProposalRun(ctx context.Context, in *proposalIDInput) (*proposalRunOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	run, err := p.Tenant.ProposalRun(ctx, in.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("no such proposal run")
	}
	if err != nil {
		return nil, internalError(ctx, d, "get proposal run", err)
	}
	_, conn, err := libraryAccess(ctx, d, run.LibraryID)
	if err != nil {
		return nil, err
	}
	list, err := p.Tenant.Proposals(ctx, run.ID)
	if err != nil {
		return nil, internalError(ctx, d, "list run proposals", err)
	}
	out := &proposalRunOutput{}
	out.Body.ID, out.Body.LibraryID, out.Body.CreatedAt = run.ID, run.LibraryID, run.CreatedAt
	out.Body.Source, out.Body.Agent = sourceOf(run.Source, run.Agent), run.Agent
	out.Body.Proposals = []ProposalSummary{}
	for _, pr := range list {
		if visible(pr, conn) {
			out.Body.Proposals = append(out.Body.Proposals, toProposalJSON(pr, run.LibraryID, int64(len(pr.ItemIDs))))
		}
	}
	return out, nil
}

// getProposal serves GET /api/v1/proposals/{id}.
func (d Deps) getProposal(ctx context.Context, in *proposalIDInput) (*proposalOutput, error) {
	p, pr, lib, err := proposalAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	return proposalDetailOutput(ctx, d, p.Tenant, pr, lib)
}

// editProposal serves PATCH /api/v1/proposals/{id}.
func (d Deps) editProposal(ctx context.Context, in *editProposalInput) (*proposalOutput, error) {
	p, _, lib, err := proposalAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	if d.PublicDemo != nil && (in.Body.Title != nil || in.Body.Explanation != nil) {
		return nil, demoRefused(demoRenameMessage)
	}
	edit := store.ProposalEdit{Title: in.Body.Title, Explanation: in.Body.Explanation}
	if in.Body.ItemIDs != nil {
		edit.ItemIDs = dedupe(in.Body.ItemIDs)
	}
	err = p.Tenant.EditProposal(ctx, in.ID, edit)
	switch {
	case errors.Is(err, store.ErrNotEditable):
		return nil, huma.Error409Conflict("this proposal can no longer be edited")
	case errors.Is(err, store.ErrUnknownItem):
		return nil, huma.Error422UnprocessableEntity("an item is not in this proposal's library")
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such proposal")
	case err != nil:
		return nil, internalError(ctx, d, "edit proposal", err)
	}
	pr, err := p.Tenant.Proposal(ctx, in.ID)
	if err != nil {
		return nil, internalError(ctx, d, "get proposal", err)
	}
	return proposalDetailOutput(ctx, d, p.Tenant, pr, lib)
}

// setProposalState serves POST /api/v1/proposals/{id}/state.
func (d Deps) setProposalState(ctx context.Context, in *setProposalStateInput) (*proposalOutput, error) {
	p, pr, lib, err := proposalAccess(ctx, d, in.ID)
	if err != nil {
		return nil, err
	}
	from := proposals.State(pr.State)
	if _, err := proposals.Transition(from, proposals.State(in.Body.State)); err != nil || !proposals.CanReview(from) {
		return nil, huma.Error409Conflict("a " + pr.State + " proposal cannot become " + in.Body.State)
	}
	err = p.Tenant.SetProposalState(ctx, pr.ID, pr.State, in.Body.State)
	switch {
	case errors.Is(err, store.ErrStateChanged):
		return nil, huma.Error409Conflict("the proposal changed; reload it and try again")
	case errors.Is(err, store.ErrNotFound):
		return nil, huma.Error404NotFound("no such proposal")
	case err != nil:
		return nil, internalError(ctx, d, "set proposal state", err)
	}
	pr, err = p.Tenant.Proposal(ctx, pr.ID)
	if err != nil {
		return nil, internalError(ctx, d, "get proposal", err)
	}
	return proposalDetailOutput(ctx, d, p.Tenant, pr, lib)
}

// proposalAccess returns one of the user's proposals and its library ID if
// they may see it: their access to the library's server is fresh, and a
// collection proposal needs Plex to report them as the server owner.
// Anything else is 404.
func proposalAccess(ctx context.Context, d Deps, id string) (auth.Principal, store.Proposal, store.Library, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return p, store.Proposal{}, store.Library{}, huma.Error401Unauthorized("sign in to continue")
	}
	pr, err := p.Tenant.Proposal(ctx, id)
	var run store.ProposalRun
	if err == nil {
		run, err = p.Tenant.ProposalRun(ctx, pr.RunID)
	}
	if errors.Is(err, store.ErrNotFound) {
		return p, store.Proposal{}, store.Library{}, huma.Error404NotFound("no such proposal")
	}
	if err != nil {
		return p, store.Proposal{}, store.Library{}, internalError(ctx, d, "get proposal", err)
	}
	_, lib, conn, err := libraryAccessOf(ctx, d, run.LibraryID)
	if err != nil {
		return p, store.Proposal{}, store.Library{}, err
	}
	if !visible(pr, conn) {
		return p, store.Proposal{}, store.Library{}, huma.Error404NotFound("no such proposal")
	}
	return p, pr, lib, nil
}

// visible reports whether the user may see a proposal on this server:
// collections are for the server owner only.
func visible(pr store.Proposal, conn store.PlexConnection) bool {
	return pr.Target != string(proposals.TargetCollection) || conn.Role == store.PlexRoleOwner
}

func proposalDetailOutput(ctx context.Context, d Deps, tn *store.Tenant, pr store.Proposal, lib store.Library) (*proposalOutput, error) {
	items, err := tn.ProposalItems(ctx, pr.ID)
	if err != nil {
		return nil, internalError(ctx, d, "list proposal items", err)
	}
	out := &proposalOutput{Body: proposalDetail{
		ProposalSummary: toProposalJSON(pr, lib.ID, int64(len(items))),
		MediaType:       lib.MediaType,
		Items:           make([]itemSummary, 0, len(items)),
	}}
	for _, it := range items {
		out.Body.Items = append(out.Body.Items, itemSummary{ID: it.ID, Title: it.Title, Year: it.Year})
	}
	if out.Body.Why, err = whyOf(ctx, tn, pr, len(items)); err != nil {
		return nil, internalError(ctx, d, "proposal why", err)
	}
	if pr.OutputID != "" {
		// A collection Mithrandir no longer manages has no title or films to show.
		var held []store.ProposalItem
		o, err := tn.ManagedOutput(ctx, pr.OutputID)
		if err == nil {
			held, err = tn.ManagedOutputItems(ctx, o.ID)
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, internalError(ctx, d, "proposal output", err)
		}
		out.Body.OutputTitle = o.Title
		out.Body.OutputItemCount = len(held)
		for _, it := range held[:min(len(held), 4)] {
			out.Body.OutputPosters = append(out.Body.OutputPosters, posterItem{ID: it.ID, Title: it.Title})
		}
	}
	if pr.State == string(proposals.Applied) {
		u, err := appliedURL(ctx, tn, pr, lib)
		if errors.Is(err, store.ErrNotFound) {
			// Nothing left to link to: the proposal still reads as applied.
			u, err = "", nil
		}
		if err != nil {
			return nil, internalError(ctx, d, "applied proposal link", err)
		}
		out.Body.PlexURL = u
	}
	return out, nil
}

// whyOf gathers the evidence behind a proposal: its type, source,
// explanation and how its items sit in existing Plex collections.
func whyOf(ctx context.Context, tn *store.Tenant, pr store.Proposal, itemCount int) (proposalWhy, error) {
	run, err := tn.ProposalRun(ctx, pr.RunID)
	if err != nil {
		return proposalWhy{}, err
	}
	cols, err := tn.ProposalPlexCollections(ctx, pr.ID)
	if err != nil {
		return proposalWhy{}, err
	}
	w := proposalWhy{
		Type: pr.Type, Source: sourceOf(run.Source, run.Agent), Agent: run.Agent, Explanation: pr.Explanation, ItemCount: itemCount,
		InCollectionCount: cols.InCollection, Collections: make([]whyCollection, 0, len(cols.Collections)),
	}
	for _, c := range cols.Collections {
		w.Collections = append(w.Collections, whyCollection{Title: c.Title, ItemCount: c.ItemCount})
	}
	return w, nil
}

// appliedURL links to an applied proposal's output in Plex Web, from the
// server's machine identifier and the output's rating key: the one its apply
// recorded, or for an addition the collection it added to, since adding
// records no apply result of its own.
func appliedURL(ctx context.Context, tn *store.Tenant, pr store.Proposal, lib store.Library) (string, error) {
	key, err := appliedKey(ctx, tn, pr)
	if err != nil {
		return "", err
	}
	conn, err := tn.PlexConnection(ctx, lib.ConnectionID)
	if err != nil {
		return "", err
	}
	return plexWebURL(conn.MachineIdentifier, pr.Target, key), nil
}

func appliedKey(ctx context.Context, tn *store.Tenant, pr store.Proposal) (string, error) {
	if pr.OutputID == "" {
		return tn.ApplyResult(ctx, pr.ID)
	}
	o, err := tn.ManagedOutput(ctx, pr.OutputID)
	if err != nil {
		return "", err
	}
	return o.RatingKey, nil
}

// plexWebURL is the Plex Web page of a collection or playlist on a server.
// A playlist has its own page, under /playlists.
func plexWebURL(machineID, kind, ratingKey string) string {
	server := "https://app.plex.tv/desktop/#!/server/" + url.PathEscape(machineID)
	if kind == string(proposals.TargetPlaylist) {
		return server + "/playlist?key=" + url.QueryEscape("/playlists/"+ratingKey)
	}
	return server + "/details?key=" + url.QueryEscape("/library/metadata/"+ratingKey)
}

func toProposalJSON(pr store.Proposal, libraryID string, itemCount int64) ProposalSummary {
	return ProposalSummary{
		ID: pr.ID, RunID: pr.RunID, LibraryID: libraryID, Type: pr.Type, Title: pr.Title, Explanation: pr.Explanation,
		Target: pr.Target, OutputID: pr.OutputID, State: pr.State, Editable: proposals.CanEditItems(proposals.State(pr.State)),
		ItemCount: itemCount, CreatedAt: pr.CreatedAt, UpdatedAt: pr.UpdatedAt,
	}
}

// dedupe drops repeated strings, keeping the first of each.
func dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// sourceOf is where a run's proposals came from, as the API names it: a
// run an agent token staged over MCP is stored as a chat run with its
// agent's name.
func sourceOf(source, agent string) string {
	if agent != "" {
		return "agent"
	}
	return source
}

// toProposalListItem shapes a row of a proposal list.
func toProposalListItem(s store.ProposalSummary, libraryID string) ProposalListItem {
	row := ProposalListItem{
		ProposalSummary: toProposalJSON(s.Proposal, libraryID, s.ItemCount),
		Source:          sourceOf(s.Source, s.Agent),
		Agent:           s.Agent,
		Posters:         make([]posterItem, 0, len(s.Posters)),
		OutputTitle:     s.OutputTitle,
	}
	for _, p := range s.Posters {
		row.Posters = append(row.Posters, posterItem{ID: p.ID, Title: p.Title})
	}
	return row
}
