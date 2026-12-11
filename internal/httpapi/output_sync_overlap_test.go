package httpapi

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// duringSync is a sync's Plex client that calls after once the sync has read
// the items of the collection ratingKey, so a test can change the collection
// while the sync is still running.
type duringSync struct {
	catalog.PMS
	ratingKey string
	after     func()
}

func (d duringSync) CollectionItems(ctx context.Context, ratingKey string) ([]plex.Movie, error) {
	items, err := d.PMS.CollectionItems(ctx, ratingKey)
	if err == nil && ratingKey == d.ratingKey {
		d.after()
	}
	return items, err
}

// A sync that read a collection before Mithrandir wrote to it says nothing
// about that write, even though it finished afterwards.
func TestAWriteWhileASyncRunsIsNotDrift(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	col := e.applyCollection(t, r)
	e.syncThenAfterSync(t, r)
	if status, _ := e.review(t, r.s, "PUT", autoApplyPath(r.libraryID, col.ID), map[string]any{"enabled": true}); status != http.StatusOK {
		t.Fatal("PUT on")
	}
	recorded, err := r.tn.ManagedOutputItems(ctx, col.ID)
	if err != nil {
		t.Fatal(err)
	}
	var added string // a film of the library the collection does not hold yet
	for _, id := range r.items {
		if !slices.ContainsFunc(recorded, func(it store.ProposalItem) bool { return it.ID == id }) {
			added = id
			break
		}
	}
	if added == "" {
		t.Fatal("the fixture has no film outside the collection")
	}

	// The next sync reads the collection. A minute later, while it is still
	// running, the auto-apply rule adds a film; it finishes a minute after.
	writes := 0
	newPMS := e.catalog.NewPMS
	e.catalog.NewPMS = func(baseURL, token string) (catalog.PMS, error) {
		pms, err := newPMS(baseURL, token)
		return duringSync{PMS: pms, ratingKey: col.RatingKey, after: func() {
			writes++
			e.advance(time.Minute)
			if err := e.plexWriter(t, r).AddToCollection(ctx, col.RatingKey, ratingKeys(t, r, added)); err != nil {
				t.Error(err)
			}
			if _, err := r.tn.RecordAutoAddition(ctx, col.ID, added); err != nil {
				t.Error(err)
			}
			e.advance(time.Minute)
		}}, err
	}
	e.syncThenAfterSync(t, r)
	e.catalog.NewPMS = newPMS
	if writes != 1 {
		t.Fatalf("the sync read the collection %d times, want 1", writes)
	}

	_, body := e.review(t, r.s, "GET", "/api/v1/outputs/"+col.ID, nil)
	if drift, _ := body["drift"].(map[string]any); body["autoApply"] != true || drift["status"] != "unknown" {
		t.Errorf("after a write during the sync = autoApply %v, drift %v; want the rule on and drift unknown", body["autoApply"], body["drift"])
	}
	if run, ok := e.resyncJob(t, r, col.ID); ok {
		t.Errorf("re-sync = %+v, want none queued", run)
	}

	// The sync after that started after the write, and sees it.
	e.syncThenAfterSync(t, r)
	_, body = e.review(t, r.s, "GET", "/api/v1/outputs/"+col.ID, nil)
	if drift, _ := body["drift"].(map[string]any); body["autoApply"] != true || drift["status"] != "in_sync" {
		t.Errorf("after the next sync = autoApply %v, drift %v; want the rule on and in sync", body["autoApply"], body["drift"])
	}
}
