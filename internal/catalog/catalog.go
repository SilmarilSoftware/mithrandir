// Package catalog syncs the movie libraries of a user's connected Plex
// servers into the store. A sync is a background job: it pages each movie
// section with GUIDs, cast and crew, studio, labels and summary in the page,
// records the section's existing collections, and soft-deletes items it no
// longer sees. A movie section the server no longer lists marks its library
// gone, which hides it but keeps its items and proposals.
package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// SyncJobType is the job type of a sync. Its payload is the connection ID.
const SyncJobType = "plex.sync"

// DefaultPageSize is how many movies a sync asks Plex for at a time.
const DefaultPageSize = 100

// ErrShortRead fails a sync whose section listing ended before the number of
// movies Plex reported, so the section's catalog is left as it was.
var ErrShortRead = errors.New("plex ended the movie listing early")

// mediaMovie is the media type of movie sections and their items. v1 syncs
// movies only.
const mediaMovie = "movie"

// Service starts syncs and runs them as jobs.
type Service struct {
	Store  *store.Store
	Sealer *seal.Sealer
	// NewPMS returns a client for one server endpoint. Outside tests it
	// dials through the SSRF guard.
	NewPMS func(baseURL, token string) (plex.PMS, error)
	// Wake, if set, tells the job runner a job was queued.
	Wake func()
	// PageSize is the movies read per request. Zero means DefaultPageSize.
	PageSize int
	// AfterSync, if set, runs once every section of a connection synced,
	// such as queueing auto-categorization. Its error fails the attempt.
	AfterSync func(ctx context.Context, tn *store.Tenant, connectionID string) error
}

// StartSync queues a sync of one of the user's connections. If a sync of it
// is already queued or running, it returns that run and started is false. A
// foreign or unknown connection is store.ErrNotFound.
func (s *Service) StartSync(ctx context.Context, tn *store.Tenant, connectionID string) (run store.JobRun, started bool, err error) {
	if _, err := tn.PlexConnection(ctx, connectionID); err != nil {
		return store.JobRun{}, false, err
	}
	run, started, err = tn.EnqueueJobOnce(ctx, SyncJobType, []byte(connectionID))
	if err != nil {
		return store.JobRun{}, false, fmt.Errorf("start sync: %w", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// Sync is the job handler for SyncJobType. Progress counts movies read out
// of the movies in the sections read so far.
func (s *Service) Sync(ctx context.Context, j *jobs.Job) error {
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("sync owner", err)
	}
	conn, err := tn.PlexConnection(ctx, string(j.Payload))
	if err != nil {
		return permanentIfNotFound("sync connection", err)
	}
	token, err := s.Sealer.Open(conn.ServerTokenSealed, connections.ServerTokenAD(conn.ID))
	if err != nil {
		return jobs.Permanent(fmt.Errorf("open server token: %w", err))
	}
	pms, err := s.NewPMS(conn.BaseURL, string(token))
	if err != nil {
		return jobs.Permanent(fmt.Errorf("plex client: %w", err))
	}
	sections, err := pms.Sections(ctx)
	if err != nil {
		return err
	}
	p := &progress{j: j}
	var seen []string
	for _, sec := range sections {
		if sec.Type != mediaMovie {
			continue
		}
		if err := s.syncSection(ctx, tn, pms, conn.ID, sec, j.ID, p); err != nil {
			return fmt.Errorf("sync section %s: %w", sec.Key, err)
		}
		seen = append(seen, sec.Key)
	}
	// Only a sync that read every section marks the rest gone, so a failed
	// one leaves the catalog as it was.
	if _, err := tn.MarkGoneLibraries(ctx, conn.ID, seen); err != nil {
		return err
	}
	if s.AfterSync != nil {
		if err := s.AfterSync(ctx, tn, conn.ID); err != nil {
			return fmt.Errorf("after sync: %w", err)
		}
	}
	return nil
}

type progress struct {
	j           *jobs.Job
	done, total int64
}

func (s *Service) syncSection(ctx context.Context, tn *store.Tenant, pms plex.PMS, connectionID string, sec plex.Section, syncID string, p *progress) error {
	lib, err := tn.SaveLibrary(ctx, connectionID, sec.Key, sec.Title, mediaMovie)
	if err != nil {
		return err
	}
	size := s.PageSize
	if size <= 0 {
		size = DefaultPageSize
	}
	start, total := 0, 0
	for {
		page, err := pms.Movies(ctx, sec.Key, start, size)
		if err != nil {
			return err
		}
		if start == 0 {
			p.total += int64(page.Total)
		}
		items := make([]store.CatalogItem, 0, len(page.Movies))
		for _, m := range page.Movies {
			items = append(items, catalogItem(m))
		}
		if err := tn.SaveLibraryItems(ctx, lib.ID, syncID, items); err != nil {
			return err
		}
		start += len(page.Movies)
		total = page.Total
		p.done += int64(len(page.Movies))
		if err := p.j.Progress(ctx, p.done, p.total); err != nil {
			return err
		}
		if len(page.Movies) == 0 || start >= page.Total {
			break
		}
	}
	if start < total {
		// Plex ended the listing early. Finishing the section now would
		// soft-delete every movie the sync did not reach.
		return fmt.Errorf("%w: read %d of %d movies", ErrShortRead, start, total)
	}
	cols, err := readCollections(ctx, pms, sec.Key)
	if err != nil {
		return err
	}
	_, err = tn.FinishLibrarySync(ctx, lib.ID, syncID, cols)
	return err
}

func readCollections(ctx context.Context, pms plex.PMS, sectionKey string) ([]store.CatalogCollection, error) {
	cols, err := pms.Collections(ctx, sectionKey)
	if err != nil {
		return nil, err
	}
	out := make([]store.CatalogCollection, 0, len(cols))
	for _, c := range cols {
		members, err := pms.CollectionItems(ctx, c.RatingKey)
		if err != nil {
			return nil, err
		}
		keys := make([]string, 0, len(members))
		for _, m := range members {
			keys = append(keys, m.RatingKey)
		}
		out = append(out, store.CatalogCollection{RatingKey: c.RatingKey, Title: c.Title, Subtype: c.Subtype, ItemRatingKeys: keys})
	}
	return out, nil
}

func catalogItem(m plex.Movie) store.CatalogItem {
	return store.CatalogItem{
		RatingKey: m.RatingKey, MediaType: mediaMovie, PlexGUID: m.GUID, Title: m.Title, Year: m.Year,
		GUIDs: m.ExternalIDs, Directors: m.Directors, Genres: m.Genres, Cast: m.Cast,
		Studio: m.Studio, Summary: m.Summary, Labels: m.Labels, Thumb: m.Thumb,
	}
}

// permanentIfNotFound fails the job at once when its owner or connection is
// gone, since retrying cannot bring them back.
func permanentIfNotFound(what string, err error) error {
	err = fmt.Errorf("%s: %w", what, err)
	if errors.Is(err, store.ErrNotFound) {
		return jobs.Permanent(err)
	}
	return err
}
