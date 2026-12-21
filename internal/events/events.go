// Package events fans out live events, such as job progress and chat
// turns, to the signed-in user's open event streams. It holds no history: a
// stream sees only what is published while it is subscribed, and the
// browser reads current state from the API when it reconnects.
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
	Trigger       string `json:"trigger,omitempty" enum:"manual,schedule" doc:"schedule for a job Mithrandir queued on its own: a sync the schedule or a Plex webhook queued, or an auto-categorization a sync queued; manual for any other job"`
}

// Job triggers: what queued a job.
const (
	TriggerManual   = "manual"
	TriggerSchedule = "schedule"
)

// TriggerOf is a job's Trigger, from whether Mithrandir queued it on its own.
func TriggerOf(scheduled bool) string {
	if scheduled {
		return TriggerSchedule
	}
	return TriggerManual
}

// Chat is one step of a chat turn, published as it happens: a piece of the
// reply, a tool call starting or finishing, a draft, the conversation's
// automatic title, or the end of the turn. Tool events carry a short
// summary, never the tool's raw result.
type Chat struct {
	ConversationID string `json:"conversationId" doc:"The conversation the turn belongs to"`
	MessageID      string `json:"messageId" doc:"The user message the turn answers"`
	Kind           string `json:"kind" enum:"token,tool_started,tool_finished,draft,title,finished,failed" doc:"What happened"`
	Text           string `json:"text,omitempty" doc:"token: the next piece of the reply"`
	Tool           string `json:"tool,omitempty" doc:"tool_started, tool_finished: the tool's name"`
	Summary        string `json:"summary,omitempty" doc:"tool_started, tool_finished: what the call asked for or found, in short"`
	DraftID        string `json:"draftId,omitempty" doc:"draft: the saved draft's ID"`
	Title          string `json:"title,omitempty" doc:"title: the conversation's new title"`
	Error          string `json:"error,omitempty" doc:"failed: why the turn failed"`
}

// The kinds of Chat event.
const (
	ChatToken        = "token"
	ChatToolStarted  = "tool_started"
	ChatToolFinished = "tool_finished"
	ChatDraft        = "draft"
	ChatTitle        = "title"
	ChatFinished     = "finished"
	ChatFailed       = "failed"
)

// AutoAdded is published when a collection's auto-apply rule adds a new
// film to it in Plex.
type AutoAdded struct {
	ID          string `json:"id" doc:"The addition's ID, for undoing it"`
	OutputID    string `json:"outputId" doc:"The managed collection the film joined"`
	OutputTitle string `json:"outputTitle" doc:"The collection's title"`
	LibraryID   string `json:"libraryId" doc:"The collection's library"`
	ItemID      string `json:"itemId" doc:"The film that joined it"`
	ItemTitle   string `json:"itemTitle" doc:"The film's title"`
}

// Staged is published when a proposal is staged outside a job, as an
// agent does over MCP, so open Review pages show it.
type Staged struct {
	ProposalID string `json:"proposalId" doc:"The staged proposal"`
	LibraryID  string `json:"libraryId" doc:"Its library"`
}

// Buffer is how many events a subscriber may fall behind before the broker
// drops it.
const Buffer = 64

// Event is what the stream sends: a Job, a Chat, an AutoAdded or a Staged.
type Event interface{ event() }

func (Job) event()       {}
func (Chat) event()      {}
func (AutoAdded) event() {}
func (Staged) event()    {}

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
	ch     chan Event
}

// Events delivers the events. It is closed when the subscription or the
// broker is closed, or when the subscriber fell more than Buffer events
// behind; the stream should then end so the client reconnects and reloads
// its state.
func (s *Subscription) Events() <-chan Event { return s.ch }

// Close ends the subscription. It is safe to call more than once.
func (s *Subscription) Close() {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	s.b.remove(s)
}

// Subscribe starts receiving the events published for userID. After Close
// it returns a subscription whose channel is already closed.
func (b *Broker) Subscribe(userID string) *Subscription {
	s := &Subscription{b: b, userID: userID, ch: make(chan Event, Buffer)}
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
func (b *Broker) Publish(userID string, ev Event) {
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
