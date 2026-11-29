package store

import (
	"context"
	"fmt"
)

// QueuedJobs counts the instance's queued jobs by type, for the metrics
// endpoint. It crosses tenants but returns only counts.
func (s *Store) QueuedJobs(ctx context.Context) (map[string]int64, error) {
	rows, err := s.q.CountQueuedJobRunsByType(ctx)
	if err != nil {
		return nil, fmt.Errorf("count queued jobs: %w", err)
	}
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		out[r.Type] = r.N
	}
	return out, nil
}

// IndexItems counts the instance's semantic index items by state, for the
// metrics endpoint: ready (in published indexes), building (embedded so far
// by indexes being built) and pending (still to embed by them). It crosses
// tenants but returns only counts.
func (s *Store) IndexItems(ctx context.Context) (map[string]int64, error) {
	rows, err := s.q.SumEmbeddingIndexItemsByState(ctx)
	if err != nil {
		return nil, fmt.Errorf("count index items: %w", err)
	}
	out := map[string]int64{"ready": 0, "building": 0, "pending": 0}
	for _, r := range rows {
		switch r.State {
		case EmbeddingIndexReady:
			out["ready"] += r.ItemsEmbedded
		case EmbeddingIndexBuilding:
			out["building"] += r.ItemsEmbedded
			out["pending"] += max(r.ItemsTotal-r.ItemsEmbedded, 0)
		}
	}
	return out, nil
}
