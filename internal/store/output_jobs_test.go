package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

const (
	testUpdateJob = "output.update"
	testDeleteJob = "output.delete"
)

// TestOutputJobsBlockEachOther checks that an update and a delete of the
// same output rule each other out, while either is queued or running, and
// that the check shares the enqueue's transaction (issue #285).
func TestOutputJobsBlockEachOther(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	_, other := mustUser(t, s, "plex-b", RoleAdmin)
	conn := mustConnection(t, tn, "conn-a")
	lib, err := tn.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	adopt := func(key string) ManagedOutput {
		t.Helper()
		o, err := tn.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: key, Title: key})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	update := func(tn *Tenant, id string) (JobRun, error) {
		return tn.StartOutputEdit(ctx, id, nil, testUpdateJob, testDeleteJob)
	}
	del := func(tn *Tenant, id string) (bool, error) {
		_, created, err := tn.EnqueueJobOnceUnless(ctx, testDeleteJob, []byte(id), testUpdateJob)
		return created, err
	}

	t.Run("a queued update blocks a delete", func(t *testing.T) {
		o := adopt("10")
		if _, err := update(tn, o.ID); err != nil {
			t.Fatal(err)
		}
		created, err := del(tn, o.ID)
		if !errors.Is(err, ErrJobBlocked) || created {
			t.Errorf("delete = %v, %v, want ErrJobBlocked", created, err)
		}
		// The error names the job that blocked it.
		var blocked *JobBlockedError
		if !errors.As(err, &blocked) || blocked.Type != testUpdateJob || !strings.HasSuffix(err.Error(), testUpdateJob) {
			t.Errorf("delete error = %v, want it to name %s", err, testUpdateJob)
		}
		// Another user's jobs are their own.
		if _, created, err := other.EnqueueJobOnceUnless(ctx, testDeleteJob, []byte(o.ID), testUpdateJob); err != nil || !created {
			t.Errorf("another user's delete = %v, %v, want queued", created, err)
		}
	})

	t.Run("a queued delete blocks an update", func(t *testing.T) {
		o := adopt("20")
		if created, err := del(tn, o.ID); err != nil || !created {
			t.Fatalf("delete = %v, %v", created, err)
		}
		if _, err := update(tn, o.ID); !errors.Is(err, ErrJobBlocked) {
			t.Errorf("update = %v, want ErrJobBlocked", err)
		}
		// The delete itself is still queued only once.
		if created, err := del(tn, o.ID); err != nil || created {
			t.Errorf("second delete = %v, %v, want the queued run", created, err)
		}
	})

	t.Run("a finished job blocks nothing", func(t *testing.T) {
		o := adopt("30")
		run, err := update(tn, o.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.FinishJob(ctx, run.ID, ""); err != nil {
			t.Fatal(err)
		}
		if created, err := del(tn, o.ID); err != nil || !created {
			t.Errorf("delete after the update = %v, %v, want queued", created, err)
		}
	})

	t.Run("racing requests queue one of the two", func(t *testing.T) {
		for i := range 20 {
			o := adopt(fmt.Sprintf("race-%d", i))
			var wg sync.WaitGroup
			var updErr, delErr error
			var delCreated bool
			wg.Add(2)
			go func() { defer wg.Done(); _, updErr = update(tn, o.ID) }()
			go func() { defer wg.Done(); delCreated, delErr = del(tn, o.ID) }()
			wg.Wait()
			updated := updErr == nil
			if !updated && !errors.Is(updErr, ErrJobBlocked) {
				t.Fatalf("update = %v", updErr)
			}
			if delErr != nil && !errors.Is(delErr, ErrJobBlocked) {
				t.Fatalf("delete = %v", delErr)
			}
			if updated == delCreated {
				t.Fatalf("update queued = %v, delete queued = %v, want exactly one", updated, delCreated)
			}
		}
	})
}
