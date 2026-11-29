package store

import (
	"context"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// Home is what the home page needs about all of the user's libraries. It is
// read with a fixed number of queries, however many libraries there are.
type Home struct {
	Connections []PlexConnection
	// Libraries are the live libraries, by title, as LibrarySummaries
	// lists them.
	Libraries []LibrarySummary
	// ActiveJobs are the queued and running jobs of every type, oldest
	// first.
	ActiveJobs []JobRun
	// LastFinished is the latest finished job of each type and payload, for
	// the types Home was asked for.
	LastFinished []JobRun
	// Indexes are every library's building and ready semantic indexes.
	Indexes []EmbeddingIndex
	// Staged counts each live library's staged proposals by library ID.
	// Collection proposals count only on a server Plex last reported the
	// user owns; a library with none is absent.
	Staged map[string]int64
	// AutoAdded are the last HomeAutoAdditions films auto-apply rules added
	// that nobody undid, newest first.
	AutoAdded []AutoAddition
}

// HomeAutoAdditions is how many of the latest auto-apply additions Home
// lists.
const HomeAutoAdditions = 5

// Home reads the home summary, with the latest finished job of each of
// finishedTypes for each payload.
func (t *Tenant) Home(ctx context.Context, finishedTypes ...string) (Home, error) {
	var h Home
	var err error
	if h.Connections, err = t.PlexConnections(ctx); err != nil {
		return h, err
	}
	if h.Libraries, err = t.LibrarySummaries(ctx); err != nil {
		return h, err
	}
	uid := nullString(t.userID)
	active, err := t.s.q.ListActiveTenantJobRuns(ctx, uid)
	if err != nil {
		return h, fmt.Errorf("list active job runs: %w", err)
	}
	h.ActiveJobs = jobRunsFromRows(active)
	finished, err := t.s.q.ListLastFinishedTenantJobRuns(ctx, db.ListLastFinishedTenantJobRunsParams{
		UserID: uid, Types: finishedTypes,
	})
	if err != nil {
		return h, fmt.Errorf("list finished job runs: %w", err)
	}
	h.LastFinished = jobRunsFromRows(finished)
	indexes, err := t.s.q.ListTenantEmbeddingIndexes(ctx, t.userID)
	if err != nil {
		return h, fmt.Errorf("list embedding indexes: %w", err)
	}
	h.Indexes = make([]EmbeddingIndex, 0, len(indexes))
	for _, r := range indexes {
		h.Indexes = append(h.Indexes, embeddingIndexFromRow(r))
	}
	staged, err := t.s.q.CountStagedProposalsByLibrary(ctx, t.userID)
	if err != nil {
		return h, fmt.Errorf("count staged proposals: %w", err)
	}
	h.Staged = make(map[string]int64, len(staged))
	for _, r := range staged {
		h.Staged[r.LibraryID] = r.Staged
	}
	if h.AutoAdded, err = t.AutoAdditions(ctx, HomeAutoAdditions); err != nil {
		return h, err
	}
	return h, nil
}

func jobRunsFromRows(rows []db.JobRun) []JobRun {
	out := make([]JobRun, 0, len(rows))
	for _, r := range rows {
		out = append(out, jobRunFromRow(r))
	}
	return out
}
