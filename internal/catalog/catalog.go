// Package catalog syncs the movie and show libraries of a user's connected
// Plex servers into the store. A sync is a background job: it pages each
// section with GUIDs, cast and crew, studio, labels and summary in the page,
// records the section's existing collections and, for a movie library, the
// user's own playlists, and soft-deletes items it no longer sees. A show is
// one item with its season and episode counts; seasons and episodes are
// never read. It reads only enabled libraries. A section the server no
// longer lists marks its library gone, which hides it but keeps its items
// and proposals.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// SyncJobType is the job type of a sync. Its payload is the connection ID.
const SyncJobType = "plex.sync"

// SyncLibraryJobType is the job type of a sync of one library, which a Plex
// webhook queues. Its payload is the library ID. It shares SyncJobType's
// queue, so it never runs beside a sync of the library's server.
const SyncLibraryJobType = "plex.sync_library"

// DefaultPageSize is how many movies a sync asks Plex for at a time. Each
// page is saved in one transaction.
const DefaultPageSize = 500

// ErrShortRead fails a sync whose section listing ended before the number of
// movies Plex reported, so the section's catalog is left as it was.
var ErrShortRead = errors.New("plex ended the movie listing early")

// The media types of the sections a sync reads, and of their items.
const (
	mediaMovie = "movie"
	mediaShow  = "show"
)

// PMS is what a sync reads from a Plex Media Server. *plex.PMSClient is
// one; tests wrap it to act in the middle of a sync.
type PMS interface {
	Sections(ctx context.Context) ([]plex.Section, error)
	Movies(ctx context.Context, sectionKey string, start, size int) (plex.MoviePage, error)
	Shows(ctx context.Context, sectionKey string, start, size int) (plex.MoviePage, error)
	Collections(ctx context.Context, sectionKey string) ([]plex.Collection, error)
	CollectionItems(ctx context.Context, ratingKey string) ([]plex.Movie, error)
	Playlists(ctx context.Context) ([]plex.Playlist, error)
	PlaylistItems(ctx context.Context, playlistKey string) ([]plex.PlaylistItem, error)
}

// Client adapts newPMS, which returns a concrete Plex client, to the
// Service's NewPMS.
func Client(newPMS func(baseURL, token string) (*plex.PMSClient, error)) func(baseURL, token string) (PMS, error) {
	return func(baseURL, token string) (PMS, error) {
		c, err := newPMS(baseURL, token)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
}

// Service starts syncs and runs them as jobs.
type Service struct {
	Store  *store.Store
	Sealer *seal.Sealer
	// NewPMS returns a client for one server endpoint. Outside tests it
	// dials through the SSRF guard.
	NewPMS func(baseURL, token string) (PMS, error)
	// Wake, if set, tells the job runner a job was queued.
	Wake func()
	// PageSize is the movies read per request. Zero means DefaultPageSize.
	PageSize int
	// Shows turns on the sync of show sections. Off, a sync reads movie
	// sections only, as before TV libraries were supported.
	Shows bool
	// AfterSync, if set, runs once a sync read every library it reads,
	// such as queueing auto-categorization, with the IDs of those libraries:
	// every enabled library of the connection, or the one library a
	// library sync read. Its error fails the attempt.
	AfterSync func(ctx context.Context, tn *store.Tenant, connectionID string, libraryIDs []string) error
	// AfterNewItems, if set, runs after AfterSync once for each library the
	// sync added items to, with the IDs of the items first seen in this
	// sync, including those an earlier failed attempt of it saved; an item a
	// sync sees again after it was deleted is not new. Its error fails the
	// attempt.
	AfterNewItems func(ctx context.Context, tn *store.Tenant, libraryID string, itemIDs []string) error
	// Observe, if set, is told how many items a sync that read every
	// section added, updated and removed. Updated items are those whose
	// details changed in Plex, or that came back after being removed.
	Observe func(added, updated, removed int64)
}

// StartSync queues a sync of one of the user's connections. If a sync of it
// is already queued or running, it returns that run and started is false. A
// foreign or unknown connection is store.ErrNotFound.
func (s *Service) StartSync(ctx context.Context, tn *store.Tenant, connectionID string) (run store.JobRun, started bool, err error) {
	return s.startSync(ctx, tn, connectionID, false)
}

// StartScheduledSync is StartSync for the sync schedule; the run records
// that the schedule queued it.
func (s *Service) StartScheduledSync(ctx context.Context, tn *store.Tenant, connectionID string) (run store.JobRun, started bool, err error) {
	return s.startSync(ctx, tn, connectionID, true)
}

// StartSyncForLibraryOn is StartSync for a library just turned on. Only a
// sync still waiting to start stands in for the new one. A running sync
// does not, since it may already have made its last check for libraries
// turned on, so a sync is queued behind it.
func (s *Service) StartSyncForLibraryOn(ctx context.Context, tn *store.Tenant, connectionID string) (run store.JobRun, started bool, err error) {
	return s.enqueueSync(ctx, tn, connectionID, tn.EnqueueJobUnlessQueued)
}

func (s *Service) startSync(ctx context.Context, tn *store.Tenant, connectionID string, scheduled bool) (run store.JobRun, started bool, err error) {
	enqueue := tn.EnqueueJobOnce
	if scheduled {
		enqueue = tn.EnqueueScheduledJobOnce
	}
	return s.enqueueSync(ctx, tn, connectionID, enqueue)
}

func (s *Service) enqueueSync(ctx context.Context, tn *store.Tenant, connectionID string, enqueue func(context.Context, string, []byte) (store.JobRun, bool, error)) (run store.JobRun, started bool, err error) {
	if _, err := tn.PlexConnection(ctx, connectionID); err != nil {
		return store.JobRun{}, false, err
	}
	run, started, err = enqueue(ctx, SyncJobType, []byte(connectionID))
	if err != nil {
		return store.JobRun{}, false, fmt.Errorf("start sync: %w", err)
	}
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, nil
}

// StartLibrarySync queues a sync of one of the user's libraries, as a Plex
// webhook does; the run records that Mithrandir queued it. If one of the
// library is already queued or running, it returns that run and started is
// false. A foreign or unknown library is store.ErrNotFound.
func (s *Service) StartLibrarySync(ctx context.Context, tn *store.Tenant, libraryID string) (run store.JobRun, started bool, err error) {
	if _, err := tn.Library(ctx, libraryID); err != nil {
		return store.JobRun{}, false, err
	}
	run, started, err = tn.EnqueueScheduledJobOnce(ctx, SyncLibraryJobType, []byte(libraryID))
	if started && s.Wake != nil {
		s.Wake()
	}
	return run, started, err
}

// connect opens a client to the user's connection with its server token.
func (s *Service) connect(ctx context.Context, tn *store.Tenant, connectionID string) (store.PlexConnection, PMS, error) {
	conn, err := tn.PlexConnection(ctx, connectionID)
	if err != nil {
		return conn, nil, permanentIfNotFound("sync connection", err)
	}
	token, err := s.Sealer.Open(conn.ServerTokenSealed, connections.ServerTokenAD(conn.ID))
	if err != nil {
		return conn, nil, jobs.Permanent(fmt.Errorf("open server token: %w", err))
	}
	pms, err := s.NewPMS(conn.BaseURL, string(token))
	if err != nil {
		return conn, nil, jobs.Permanent(fmt.Errorf("plex client: %w", err))
	}
	return conn, pms, nil
}

// SyncLibrary is the job handler for SyncLibraryJobType: Sync for one
// library. It reads that library's movies and collections and the user's
// playlists, and runs AfterSync and AfterNewItems for it alone. It leaves
// the server's other libraries as they are, so only a sync of the whole
// server finds libraries turned on, removed or added in Plex. A library
// turned off, or whose section Plex no longer lists, is left to that sync.
func (s *Service) SyncLibrary(ctx context.Context, j *jobs.Job) error {
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("sync owner", err)
	}
	lib, err := tn.Library(ctx, string(j.Payload))
	if err != nil {
		return permanentIfNotFound("sync library", err)
	}
	if !lib.Enabled {
		return nil
	}
	conn, pms, err := s.connect(ctx, tn, lib.ConnectionID)
	if err != nil {
		return err
	}
	sections, err := pms.Sections(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(sections, func(sec plex.Section) bool { return s.reads(sec) && sec.Key == lib.SectionKey })
	if i < 0 {
		return nil
	}
	if lib, err = tn.SaveLibrary(ctx, conn.ID, lib.SectionKey, sections[i].Title, sections[i].Type, false); err != nil {
		return err
	}
	// A TV library keeps no playlists, so its sync reads none.
	var pls []store.CatalogPlaylist
	if lib.MediaType != mediaShow {
		if pls, err = readPlaylists(ctx, pms); err != nil {
			return err
		}
	}
	if err := s.syncLibrary(ctx, tn, pms, lib, pls, j, &progress{j: j}); err != nil {
		return fmt.Errorf("sync section %s: %w", lib.SectionKey, err)
	}
	return s.after(ctx, tn, j, conn.ID, []string{lib.ID})
}

// Sync is the job handler for SyncJobType. Progress counts movies read out
// of the movies in the sections read so far.
func (s *Service) Sync(ctx context.Context, j *jobs.Job) error {
	tn, err := s.Store.Tenant(ctx, j.UserID)
	if err != nil {
		return permanentIfNotFound("sync owner", err)
	}
	conn, pms, err := s.connect(ctx, tn, string(j.Payload))
	if err != nil {
		return err
	}
	sections, err := pms.Sections(ctx)
	if err != nil {
		return err
	}
	// Every section is recorded before any is read, so a sync that
	// fails part way still records the whole server. An admin's libraries
	// start off and are listed but not read until the admin turns them on.
	// A member cannot turn libraries on, so all of theirs are on: new ones
	// start on, and one an older version left off is turned on.
	owner, err := tn.User(ctx)
	if err != nil {
		return permanentIfNotFound("sync owner", err)
	}
	member := owner.Role != store.RoleAdmin
	if member {
		if err := tn.TurnOnMemberLibraries(ctx, conn.ID); err != nil {
			return err
		}
	}
	var libs []store.Library
	var seen []string
	for _, sec := range sections {
		if !s.reads(sec) {
			continue
		}
		lib, err := tn.SaveLibrary(ctx, conn.ID, sec.Key, sec.Title, sec.Type, member)
		if err != nil {
			return err
		}
		libs = append(libs, lib)
		seen = append(seen, sec.Key)
	}
	pls, err := readPlaylists(ctx, pms)
	if err != nil {
		return err
	}
	all := libs
	p := &progress{j: j}
	read := map[string]bool{}
	var order []string // libraries in the order they were read
	for len(libs) > 0 {
		for _, lib := range libs {
			if !lib.Enabled || read[lib.ID] {
				continue // An off library keeps what an earlier sync read, and its synced time.
			}
			if err := s.syncLibrary(ctx, tn, pms, lib, pls, j, p); err != nil {
				return fmt.Errorf("sync section %s: %w", lib.SectionKey, err)
			}
			read[lib.ID] = true
			order = append(order, lib.ID)
		}
		// An admin may have turned a library on while this sync ran: read
		// it too. One turned on after this last check gets a sync of its
		// own (StartSyncForLibraryOn).
		if libs, err = s.turnedOn(ctx, tn, conn.ID, seen, read); err != nil {
			return err
		}
	}
	// A library that stayed off was seen but not read, so no finished
	// library sync brought it back if it was gone.
	for _, lib := range all {
		if !read[lib.ID] {
			if err := tn.KeepLibrary(ctx, lib.ID); err != nil {
				return err
			}
		}
	}
	// Only a sync that read every section marks the rest gone, so a failed
	// one leaves the catalog as it was.
	if _, err := tn.MarkGoneLibraries(ctx, conn.ID, seen); err != nil {
		return err
	}
	if s.Observe != nil {
		s.Observe(p.added, p.changed, p.removed)
	}
	return s.after(ctx, tn, j, conn.ID, order)
}

// reads reports whether a sync reads a section of this type.
func (s *Service) reads(sec plex.Section) bool {
	return sec.Type == mediaMovie || s.Shows && sec.Type == mediaShow
}

// after runs AfterSync for the libraries a sync read, in order, then
// AfterNewItems for each that it added items to.
func (s *Service) after(ctx context.Context, tn *store.Tenant, j *jobs.Job, connectionID string, order []string) error {
	if s.AfterSync != nil {
		if err := s.AfterSync(ctx, tn, connectionID, order); err != nil {
			return fmt.Errorf("after sync: %w", err)
		}
	}
	if s.AfterNewItems != nil {
		for _, id := range order {
			// The store, not this attempt, says what is new: an earlier
			// attempt of this sync may have saved the new items already.
			added, err := tn.FirstSyncedItemIDs(ctx, id, j.ID)
			if err != nil {
				return err
			}
			if len(added) > 0 {
				if err := s.AfterNewItems(ctx, tn, id, added); err != nil {
					return fmt.Errorf("after new items: %w", err)
				}
			}
		}
	}
	return nil
}

// turnedOn returns the connection's enabled libraries that are not in read
// and whose sections Plex listed in seen. A library whose section Plex
// removed is not read; the sync marks it gone.
func (s *Service) turnedOn(ctx context.Context, tn *store.Tenant, connectionID string, seen []string, read map[string]bool) ([]store.Library, error) {
	all, err := tn.Libraries(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.Library
	for _, l := range all {
		if l.ConnectionID == connectionID && l.Enabled && !read[l.ID] && slices.Contains(seen, l.SectionKey) {
			out = append(out, l)
		}
	}
	return out, nil
}

// progress counts the movies a sync read out of the total, and those it
// added, changed and removed.
type progress struct {
	j                       *jobs.Job
	done, total             int64
	added, changed, removed int64
}

// syncLibrary reads one library's movies or shows and its collections, and
// records the user's playlists pls under a movie library. A playlist of a
// show library holds episodes, which a sync never reads. The library's sync
// is recorded as started when the job did: pls was read then, before any
// library.
func (s *Service) syncLibrary(ctx context.Context, tn *store.Tenant, pms PMS, lib store.Library, pls []store.CatalogPlaylist, j *jobs.Job, p *progress) error {
	syncID := j.ID
	size := s.PageSize
	if size <= 0 {
		size = DefaultPageSize
	}
	list := pms.Movies
	if lib.MediaType == mediaShow {
		list = pms.Shows
	}
	start, total := 0, 0
	for {
		page, err := list(ctx, lib.SectionKey, start, size)
		if err != nil {
			return err
		}
		if start == 0 {
			p.total += int64(page.Total)
		}
		items := make([]store.CatalogItem, 0, len(page.Movies))
		for _, m := range page.Movies {
			items = append(items, catalogItem(m, lib.MediaType))
		}
		saved, err := tn.SyncLibraryItems(ctx, lib.ID, syncID, items)
		if err != nil {
			return err
		}
		p.added += int64(len(saved.Added))
		p.changed += int64(saved.Changed)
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
	cols, err := readCollections(ctx, pms, lib.SectionKey)
	if err != nil {
		return err
	}
	removed, err := tn.FinishLibrarySync(ctx, lib.ID, syncID, j.StartedAt, cols)
	if err != nil {
		return err
	}
	p.removed += removed
	if lib.MediaType == mediaShow {
		return nil
	}
	return tn.SaveLibraryPlaylists(ctx, lib.ID, syncID, pls)
}

// readPlaylists reads the regular video playlists of the account whose
// token the client holds, with their entries. Plex keeps playlists per
// account, so each user's sync sees only their own. Smart playlists are
// left out: their entries come from rules, so Mithrandir cannot manage
// them. An account with none gives an empty slice.
func readPlaylists(ctx context.Context, pms PMS) ([]store.CatalogPlaylist, error) {
	pls, err := pms.Playlists(ctx)
	if err != nil {
		return nil, fmt.Errorf("read playlists: %w", err)
	}
	out := []store.CatalogPlaylist{}
	for _, pl := range pls {
		if pl.Smart {
			continue
		}
		items, err := pms.PlaylistItems(ctx, pl.RatingKey)
		if errors.Is(err, plex.ErrNotFound) {
			continue // Deleted since the list was read: gone, as the next list would say.
		}
		if err != nil {
			return nil, fmt.Errorf("read playlist %s: %w", pl.RatingKey, err)
		}
		entries := make([]store.PlaylistEntry, 0, len(items))
		for _, it := range items {
			entries = append(entries, store.PlaylistEntry{PlaylistItemID: it.PlaylistItemID, RatingKey: it.Movie.RatingKey})
		}
		out = append(out, store.CatalogPlaylist{RatingKey: pl.RatingKey, Title: pl.Title, Entries: entries})
	}
	return out, nil
}

func readCollections(ctx context.Context, pms PMS, sectionKey string) ([]store.CatalogCollection, error) {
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
		out = append(out, store.CatalogCollection{RatingKey: c.RatingKey, Title: c.Title, Subtype: c.Subtype, Smart: c.Smart, ItemRatingKeys: keys})
	}
	return out, nil
}

func catalogItem(m plex.Movie, mediaType string) store.CatalogItem {
	return store.CatalogItem{
		RatingKey: m.RatingKey, MediaType: mediaType, PlexGUID: m.GUID, Title: m.Title, Year: m.Year,
		GUIDs: m.ExternalIDs, Directors: m.Directors, Genres: m.Genres, Cast: m.Cast,
		Studio: m.Studio, Summary: m.Summary, Labels: m.Labels, Thumb: m.Thumb, Duration: m.Duration,
		Seasons: m.Seasons, Episodes: m.Episodes,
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
