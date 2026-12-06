package outputs

import (
	"reflect"
	"testing"
	"time"
)

func TestComputeDrift(t *testing.T) {
	written := time.UnixMilli(1_000_000)
	after, before := written.Add(time.Minute), written.Add(-time.Minute)
	tests := []struct {
		name     string
		recorded []string
		mirror   Mirror
		want     Drift
	}{
		{
			name:     "never synced",
			recorded: []string{"a"},
			mirror:   Mirror{},
			want:     Drift{Status: DriftUnknown, InPlexOnly: []string{}, RecordedOnly: []string{}},
		},
		{
			name:     "a sync that started before the write",
			recorded: []string{"a"},
			mirror:   Mirror{SyncStarted: before, Found: true, ItemIDs: []string{"b"}},
			want:     Drift{Status: DriftUnknown, InPlexOnly: []string{}, RecordedOnly: []string{}},
		},
		{
			name:     "a sync that started at the moment of the write counts",
			recorded: []string{"a"},
			mirror:   Mirror{SyncStarted: written, Found: true, ItemIDs: []string{"a"}},
			want:     Drift{Status: DriftNone, InPlexOnly: []string{}, RecordedOnly: []string{}},
		},
		{
			name:     "same items in another order",
			recorded: []string{"a", "b", "c"},
			mirror:   Mirror{SyncStarted: after, Found: true, ItemIDs: []string{"c", "a", "b"}},
			want:     Drift{Status: DriftNone, InPlexOnly: []string{}, RecordedOnly: []string{}},
		},
		{
			name:     "plex gained and lost items",
			recorded: []string{"a", "b", "c"},
			mirror:   Mirror{SyncStarted: after, Found: true, ItemIDs: []string{"d", "a", "e"}},
			want:     Drift{Status: DriftChanged, InPlexOnly: []string{"d", "e"}, RecordedOnly: []string{"b", "c"}},
		},
		{
			name:     "plex only gained",
			recorded: []string{"a"},
			mirror:   Mirror{SyncStarted: after, Found: true, ItemIDs: []string{"a", "b", "b"}},
			want:     Drift{Status: DriftChanged, InPlexOnly: []string{"b"}, RecordedOnly: []string{}},
		},
		{
			name:     "plex emptied it",
			recorded: []string{"a", "b"},
			mirror:   Mirror{SyncStarted: after, Found: true},
			want:     Drift{Status: DriftChanged, InPlexOnly: []string{}, RecordedOnly: []string{"a", "b"}},
		},
		{
			name:     "gone from plex",
			recorded: []string{"a"},
			mirror:   Mirror{SyncStarted: after},
			want:     Drift{Status: DriftMissing, InPlexOnly: []string{}, RecordedOnly: []string{}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ComputeDrift(tt.recorded, written, tt.mirror)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ComputeDrift = %+v, want %+v", got, tt.want)
			}
		})
	}
}
