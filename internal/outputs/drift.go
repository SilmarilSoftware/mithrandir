package outputs

import "time"

// DriftStatus says how a managed output in Plex compares with what
// Mithrandir recorded for it.
type DriftStatus string

// The drift statuses.
const (
	// DriftUnknown means no sync has started since Mithrandir last wrote
	// the output, or there is no mirror of its kind yet.
	DriftUnknown DriftStatus = "unknown"
	// DriftNone means Plex holds exactly the recorded items.
	DriftNone DriftStatus = "in_sync"
	// DriftChanged means Plex holds items Mithrandir did not record, or
	// lacks some it did.
	DriftChanged DriftStatus = "drifted"
	// DriftMissing means the last sync did not find the output in Plex.
	DriftMissing DriftStatus = "missing"
)

// Mirror is what the last sync saw of one output in Plex.
type Mirror struct {
	// SyncStarted is when the library's last finished sync started; zero
	// if none has finished, or if there is no mirror of the output's kind.
	SyncStarted time.Time
	// Found is whether that sync saw the output.
	Found bool
	// ItemIDs are the items the sync saw in it.
	ItemIDs []string
}

// Drift compares an output in Plex with what Mithrandir recorded.
type Drift struct {
	Status DriftStatus
	// InPlexOnly are items Plex holds that Mithrandir did not record, in
	// the mirror's order.
	InPlexOnly []string
	// RecordedOnly are recorded items Plex does not hold, in recorded order.
	RecordedOnly []string
}

// ComputeDrift compares the items Mithrandir recorded for an output, last
// written at writtenAt, with what the last sync saw. A sync that started
// before the write says nothing about it, even if it finished afterwards:
// it may have read the output before the write.
func ComputeDrift(recorded []string, writtenAt time.Time, m Mirror) Drift {
	d := Drift{Status: DriftUnknown, InPlexOnly: []string{}, RecordedOnly: []string{}}
	if m.SyncStarted.IsZero() || m.SyncStarted.Before(writtenAt) {
		return d
	}
	if !m.Found {
		d.Status = DriftMissing
		return d
	}
	d.InPlexOnly = missingFrom(m.ItemIDs, recorded)
	d.RecordedOnly = missingFrom(recorded, m.ItemIDs)
	d.Status = DriftNone
	if len(d.InPlexOnly) > 0 || len(d.RecordedOnly) > 0 {
		d.Status = DriftChanged
	}
	return d
}

// missingFrom returns the IDs of from that are not in in, in order, once each.
func missingFrom(from, in []string) []string {
	have := make(map[string]bool, len(in))
	for _, id := range in {
		have[id] = true
	}
	out := []string{}
	for _, id := range from {
		if !have[id] {
			out = append(out, id)
			have[id] = true
		}
	}
	return out
}
