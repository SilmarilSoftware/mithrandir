// Package events fans out live events, such as job progress, to the
// signed-in user's open event streams. It holds no history: a stream sees
// only what is published while it is subscribed, and the browser reads
// current state from the API when it reconnects.
package events

import "sync"

// Job is a job run's state, published whenever a job starts, reports
// progress, is retried or finishes.
type Job struct {
	ID            string `json:"id" doc:"Job run ID"`
	Type          string `json:"type" example:"plex.sync" doc:"Job type"`
	Status        string `json:"status" enum:"queued,running,succeeded,failed" doc:"Where the job is in its life"`
	Attempts      int    `json:"attempts" doc:"Attempts started so far"`
	ProgressDone  int64  `json:"progressDone" doc:"Units of work done"`
	ProgressTotal int64  `json:"progressTotal" doc:"Units of work in total, or 0 when unknown"`
	Error         string `json:"error,omitempty" doc:"Why the last attempt failed"`
}

// Buffer is how many events a subscriber may fall behind before the broker
// drops it.
const Buffer = 64

// Broker routes events to the subscriptions of the user they belong to.
// The zero value is not usable; call NewBroker.
type Broker struct {
	mu     sync.Mutex
	subs   map[string]map[*Subscription]struct{}
	closed bool
}

// NewBroker returns a broker with no subscriptions.
func NewBroker() *Broker {
	return &Broker{subs: map[string]map[*Subscription]struct{}{}}
}

// Subscription receives one user's events until it is closed.
type Subscription struct {
	b      *Broker
	userID string
	ch     chan any
}

// Events delivers the events. It is closed when the subscription or the
// broker is closed, or when the subscriber fell more than Buffer events
// behind; the stream should then end so the client reconnects and reloads
// its state.
func (s *Subscription) Events() <-chan any { return s.ch }

// Close ends the subscription. It is safe to call more than once.
func (s *Subscription) Close() {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	s.b.remove(s)
}

// Subscribe starts receiving the events published for userID. After Close
// it returns a subscription whose channel is already closed.
func (b *Broker) Subscribe(userID string) *Subscription {
	s := &Subscription{b: b, userID: userID, ch: make(chan any, Buffer)}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		close(s.ch)
		return s
	}
	if b.subs[userID] == nil {
		b.subs[userID] = map[*Subscription]struct{}{}
	}
	b.subs[userID][s] = struct{}{}
	return s
}

// Publish sends ev to every subscription of userID without blocking. An
// empty userID (an instance job) reaches no one.
func (b *Broker) Publish(userID string, ev any) {
	if b == nil || userID == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for s := range b.subs[userID] {
		select {
		case s.ch <- ev:
		default:
			b.remove(s)
		}
	}
}

// Close ends every subscription and refuses new ones, so open event
// streams finish and a graceful shutdown need not wait for clients to
// disconnect. It is safe to call more than once.
func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for _, set := range b.subs {
		for s := range set {
			b.remove(s)
		}
	}
}

// remove drops s and closes its channel. b.mu must be held.
func (b *Broker) remove(s *Subscription) {
	set := b.subs[s.userID]
	if _, ok := set[s]; !ok {
		return
	}
	delete(set, s)
	if len(set) == 0 {
		delete(b.subs, s.userID)
	}
	close(s.ch)
}
