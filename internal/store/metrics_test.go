package store

import (
	"context"
	"maps"
	"testing"
)

func TestQueuedJobsCountsEveryUsersQueuedJobsByType(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	for _, enq := range []struct {
		tn  *Tenant
		typ string
	}{{a, "plex.sync"}, {b, "plex.sync"}, {a, "categorize"}} {
		if _, err := enq.tn.EnqueueJob(ctx, enq.typ, nil); err != nil {
			t.Fatal(err)
		}
	}
	run, ok, err := s.ReceiveJob(ctx)
	if err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	got, err := s.QueuedJobs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"plex.sync": 2, "categorize": 1}
	want[run.Type]-- // The received job is running, not queued.
	if want[run.Type] == 0 {
		delete(want, run.Type)
	}
	if !maps.Equal(got, want) {
		t.Errorf("QueuedJobs = %v, want %v", got, want)
	}
}

func TestIndexItemsCountsEveryUsersIndexesByState(t *testing.T) {
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleAdmin)
	libA, itemsA := mustLibraryItems(t, a, "conn-a", "Alpha", "Beta")
	ready, err := a.StartEmbeddingIndex(ctx, libA.ID, "fp", 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SaveEmbeddings(ctx, ready.ID, []ItemEmbedding{
		{ItemID: itemsA[0], ContentHash: "h0", Vector: []float32{1}},
		{ItemID: itemsA[1], ContentHash: "h1", Vector: []float32{2}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PublishEmbeddingIndex(ctx, ready.ID); err != nil {
		t.Fatal(err)
	}
	libB, itemsB := mustLibraryItems(t, b, "conn-b", "Gamma", "Delta", "Epsilon")
	building, err := b.StartEmbeddingIndex(ctx, libB.ID, "fp", 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SaveEmbeddings(ctx, building.ID, []ItemEmbedding{{ItemID: itemsB[0], ContentHash: "h0", Vector: []float32{1}}}); err != nil {
		t.Fatal(err)
	}

	got, err := s.IndexItems(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int64{"ready": 2, "building": 1, "pending": 2}; !maps.Equal(got, want) {
		t.Errorf("IndexItems = %v, want %v", got, want)
	}
}
