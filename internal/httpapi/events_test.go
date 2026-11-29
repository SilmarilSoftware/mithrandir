package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type sseEvent struct {
	name, data string
}

// eventStream is an open GET /api/v1/events response, read one event at a
// time on a goroutine so a test can bound each read without sleeping.
type eventStream struct {
	events chan sseEvent
	resp   *http.Response
}

func (e *authEnv) openEvents(t *testing.T, token string) *eventStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, e.srv.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: e.cookies.SessionName(), Value: token})
	resp, err := http.DefaultClient.Do(r) //nolint:bodyclose // closed in t.Cleanup below
	if err != nil {
		t.Fatal(err)
	}
	s := &eventStream{events: make(chan sseEvent, 32), resp: resp}
	go func() {
		defer close(s.events)
		sc := bufio.NewScanner(resp.Body)
		var ev sseEvent
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if ev.name != "" || ev.data != "" {
					s.events <- ev
				}
				ev = sseEvent{}
			case strings.HasPrefix(line, "event: "):
				ev.name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				ev.data += strings.TrimPrefix(line, "data: ")
			}
		}
	}()
	t.Cleanup(func() { cancel(); _ = resp.Body.Close() })
	return s
}

// next returns the next event. The timeout only bounds a broken test; a
// passing test never waits on it.
func (s *eventStream) next(t *testing.T) sseEvent {
	t.Helper()
	select {
	case ev, ok := <-s.events:
		if !ok {
			t.Fatal("event stream ended")
		}
		return ev
	case <-time.After(10 * time.Second):
		t.Fatal("no event within 10s")
	}
	return sseEvent{}
}

func TestEventsRequiresSession(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	if got := e.status(t, req{method: "GET", path: "/api/v1/events"}); got != http.StatusUnauthorized {
		t.Fatalf("GET events without a session = %d, want 401", got)
	}
}

func TestEventsStreamOwnJobProgress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	alice := e.signIn(t, "plex-a", store.RoleAdmin)
	bob := e.signIn(t, "plex-b", store.RoleMember)

	runner := jobs.New(e.st, jobs.Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Events: e.events,
	})
	runner.Register("plex.sync", func(ctx context.Context, j *jobs.Job) error {
		for done := int64(1); done <= 2; done++ {
			if err := j.Progress(ctx, done, 2); err != nil {
				return err
			}
		}
		return nil
	})

	aliceStream, bobStream := e.openEvents(t, alice.Token), e.openEvents(t, bob.Token)
	for name, s := range map[string]*eventStream{"alice": aliceStream, "bob": bobStream} {
		if s.resp.StatusCode != http.StatusOK || !strings.HasPrefix(s.resp.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatalf("%s: GET events = %d %q", name, s.resp.StatusCode, s.resp.Header.Get("Content-Type"))
		}
		if ev := s.next(t); ev.name != "ready" {
			t.Fatalf("%s: first event = %+v, want ready", name, ev)
		}
	}

	enqueue := func(userID string) store.JobRun {
		tn, err := e.st.Tenant(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		run, err := tn.EnqueueJob(ctx, "plex.sync", nil)
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	aliceJob := enqueue(alice.Session.UserID)
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}

	want := []events.Job{
		{ID: aliceJob.ID, Type: "plex.sync", Status: "running", Attempts: 1, Trigger: "manual"},
		{ID: aliceJob.ID, Type: "plex.sync", Status: "running", Attempts: 1, ProgressDone: 1, ProgressTotal: 2, Trigger: "manual"},
		{ID: aliceJob.ID, Type: "plex.sync", Status: "running", Attempts: 1, ProgressDone: 2, ProgressTotal: 2, Trigger: "manual"},
		{ID: aliceJob.ID, Type: "plex.sync", Status: "succeeded", Attempts: 1, ProgressDone: 2, ProgressTotal: 2, Trigger: "manual"},
	}
	for i, w := range want {
		ev := aliceStream.next(t)
		var got events.Job
		if err := json.Unmarshal([]byte(ev.data), &got); ev.name != "job" || err != nil || got != w {
			t.Fatalf("alice event %d = %s %s (%v), want job %+v", i, ev.name, ev.data, err, w)
		}
	}

	// Bob's own job is the first thing his stream shows: nothing of
	// Alice's reached it.
	bobJob := enqueue(bob.Session.UserID)
	if _, err := runner.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	ev := bobStream.next(t)
	var got events.Job
	if err := json.Unmarshal([]byte(ev.data), &got); ev.name != "job" || err != nil || got.ID != bobJob.ID {
		t.Fatalf("bob's first job event = %s %s, want his job %s", ev.name, ev.data, bobJob.ID)
	}
}

// Server.Shutdown does not cancel requests in flight, so the app closes the
// broker on shutdown to end open streams. Without that, shutdown would wait
// for every browser tab to disconnect.
func TestShutdownEndsOpenStreams(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	s := e.openEvents(t, e.signIn(t, "plex-a", store.RoleMember).Token)
	if ev := s.next(t); ev.name != "ready" {
		t.Fatalf("first event = %+v, want ready", ev)
	}
	e.srv.Config.RegisterOnShutdown(e.events.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := e.srv.Config.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown with a stream open: %v", err)
	}
	if ev, open := <-s.events; open {
		t.Fatalf("stream still open after shutdown, got %+v", ev)
	}
}

func TestEventsStreamChatSteps(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	alice := e.signIn(t, "plex-a", store.RoleAdmin)
	s := e.openEvents(t, alice.Token)
	if ev := s.next(t); ev.name != "ready" {
		t.Fatalf("first event = %+v, want ready", ev)
	}
	sent := events.Chat{ConversationID: "conv-1", MessageID: "msg-1", Kind: events.ChatToken, Text: "Here are"}
	e.events.Publish(alice.Session.UserID, sent)
	ev := s.next(t)
	var got events.Chat
	if err := json.Unmarshal([]byte(ev.data), &got); err != nil || ev.name != "chat" || got != sent {
		t.Fatalf("event = %+v (%v), want chat %+v", ev, err, sent)
	}
}
