package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/metrics"
	"github.com/SilmarilSoftware/mithrandir/internal/metrics/metricstest"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

type env struct {
	st     *store.Store
	tenant *store.Tenant
	runner *Runner
}

// setup opens a migrated store with a fixed clock and a runner with no
// backoff, so Drain runs retries in the same call.
func setup(t *testing.T) env {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "mithrandir.db"), store.Options{Clock: func() time.Time { return t0 }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := st.Tenant(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	r := New(st, Options{
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Backoff: func(int) time.Duration { return 0 },
	})
	return env{st: st, tenant: tn, runner: r}
}

// enqueue queues a plex.sync job for the test user.
func (e env) enqueue(t *testing.T) store.JobRun {
	t.Helper()
	run, err := e.tenant.EnqueueJob(context.Background(), "plex.sync", []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func (e env) run(t *testing.T, id string) store.JobRun {
	t.Helper()
	run, err := e.tenant.JobRun(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func (e env) drain(t *testing.T) int {
	t.Helper()
	n, err := e.runner.Drain(context.Background())
	if err != nil {
		t.Fatalf("Drain: %v", err)
	}
	return n
}

func TestHandlerRunsAndRecordsProgress(t *testing.T) {
	t.Parallel()
	e := setup(t)
	var (
		seen    Job
		ctxsRun string
	)
	e.runner.Register("plex.sync", func(ctx context.Context, j *Job) error {
		seen, ctxsRun = *j, store.JobRunID(ctx)
		for done := int64(1); done <= 3; done++ {
			if err := j.Progress(ctx, done, 3); err != nil {
				return err
			}
		}
		// Progress is visible while the job runs.
		if got := e.run(t, j.ID); got.Status != store.JobRunning || got.ProgressDone != 3 {
			t.Errorf("mid-run = %+v", got)
		}
		return nil
	})
	queued := e.enqueue(t)

	if n := e.drain(t); n != 1 {
		t.Errorf("Drain ran %d attempts, want 1", n)
	}
	if seen.ID != queued.ID || seen.UserID != e.tenant.UserID() || string(seen.Payload) != "payload" || seen.Attempt != 1 || !seen.StartedAt.Equal(t0) {
		t.Errorf("handler saw %+v", seen)
	}
	// The model calls a handler makes are recorded under its run.
	if ctxsRun != queued.ID {
		t.Errorf("the handler's context names run %q, want %q", ctxsRun, queued.ID)
	}
	got := e.run(t, queued.ID)
	if got.Status != store.JobSucceeded || got.ProgressDone != 3 || got.ProgressTotal != 3 || got.Error != "" || got.FinishedAt.IsZero() {
		t.Errorf("finished run = %+v", got)
	}
	if n := e.drain(t); n != 0 {
		t.Errorf("second Drain ran %d attempts, want 0", n)
	}
}

func TestFailedAttemptsRetryUntilTheyPass(t *testing.T) {
	t.Parallel()
	e := setup(t)
	calls := 0
	e.runner.Register("plex.sync", func(_ context.Context, j *Job) error {
		calls++
		if j.Attempt < 3 {
			return fmt.Errorf("attempt %d: plex said 503", j.Attempt)
		}
		return nil
	})
	queued := e.enqueue(t)
	e.drain(t)
	if got := e.run(t, queued.ID); got.Status != store.JobSucceeded || got.Attempts != 3 || calls != 3 {
		t.Errorf("run = %+v after %d calls, want success on attempt 3", got, calls)
	}
}

func TestFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		register     bool
		handler      Handler
		wantAttempts int
		wantErr      string
	}{
		{
			name: "gives up after MaxAttempts", register: true,
			handler:      func(context.Context, *Job) error { return errors.New("plex said 503") },
			wantAttempts: 3, wantErr: "plex said 503",
		},
		{
			name: "permanent error fails at once", register: true,
			handler:      func(context.Context, *Job) error { return Permanent(errors.New("token rejected")) },
			wantAttempts: 1, wantErr: "token rejected",
		},
		{
			name: "panic fails the attempt", register: true,
			handler:      func(context.Context, *Job) error { panic("boom") },
			wantAttempts: 3, wantErr: "job panicked: boom",
		},
		{
			name: "unknown job type", register: false,
			wantAttempts: 1, wantErr: "no handler registered for job type plex.sync",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			if tt.register {
				e.runner.Register("plex.sync", tt.handler)
			}
			queued := e.enqueue(t)
			e.drain(t)
			got := e.run(t, queued.ID)
			if got.Status != store.JobFailed || got.Attempts != tt.wantAttempts || got.Error != tt.wantErr {
				t.Errorf("run = status %s, attempts %d, error %q; want failed, %d, %q",
					got.Status, got.Attempts, got.Error, tt.wantAttempts, tt.wantErr)
			}
		})
	}
}

func TestBackoffDelaysTheRetry(t *testing.T) {
	t.Parallel()
	e := setup(t)
	r := New(e.st, Options{
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Backoff: func(int) time.Duration { return time.Hour },
	})
	r.Register("plex.sync", func(context.Context, *Job) error { return errors.New("plex said 503") })
	queued := e.enqueue(t)
	if n, err := r.Drain(context.Background()); err != nil || n != 1 {
		t.Fatalf("Drain = %d, %v; want one attempt, then the retry waits", n, err)
	}
	if got := e.run(t, queued.ID); got.Status != store.JobQueued || got.Attempts != 1 || got.Error != "plex said 503" {
		t.Errorf("run = %+v, want queued for a later retry", got)
	}
}

func TestInFlightJobsRecoverOnStartup(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := context.Background()
	queued := e.enqueue(t)
	// A previous process took the job and died before finishing it.
	if _, ok, err := e.st.ReceiveJob(ctx); err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	e.runner.Register("plex.sync", func(context.Context, *Job) error { return nil })
	if n := e.drain(t); n != 0 {
		t.Fatalf("Drain before recovery ran %d attempts; the job should still be hidden", n)
	}

	if n, err := e.runner.Recover(ctx); err != nil || n != 1 {
		t.Fatalf("Recover = %d, %v; want 1", n, err)
	}
	e.drain(t)
	if got := e.run(t, queued.ID); got.Status != store.JobSucceeded || got.Attempts != 2 {
		t.Errorf("run = %+v, want success on attempt 2", got)
	}
}

func TestShutdownLeavesTheJobForRecovery(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	e.runner.Register("plex.sync", func(ctx context.Context, _ *Job) error {
		cancel() // shutdown arrives mid-job
		return ctx.Err()
	})
	queued := e.enqueue(t)
	if _, err := e.runner.Drain(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Drain error = %v, want context.Canceled", err)
	}
	if got := e.run(t, queued.ID); got.Status != store.JobRunning || got.Error != "" {
		t.Errorf("run = %+v, want left running", got)
	}
	if n, _ := e.runner.Recover(context.Background()); n != 1 {
		t.Errorf("Recover = %d, want 1", n)
	}
}

func TestGivesUpOnAJobThatKeepsBeingInterrupted(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := context.Background()
	queued := e.enqueue(t)
	for range 3 {
		if _, ok, err := e.st.ReceiveJob(ctx); err != nil || !ok {
			t.Fatalf("ReceiveJob = %v, %v", ok, err)
		}
		if _, err := e.runner.Recover(ctx); err != nil {
			t.Fatal(err)
		}
	}
	called := false
	e.runner.Register("plex.sync", func(context.Context, *Job) error { called = true; return nil })
	e.drain(t)
	got := e.run(t, queued.ID)
	if called || got.Status != store.JobFailed || !strings.HasPrefix(got.Error, "gave up after 3 attempts") {
		t.Errorf("run = %+v (handler called: %v), want failed without running", got, called)
	}
}

func TestRunProcessesJobsUntilCancelled(t *testing.T) {
	t.Parallel()
	e := setup(t)
	done := make(chan string, 1)
	e.runner.Register("plex.sync", func(_ context.Context, j *Job) error { done <- j.ID; return nil })
	queued := e.enqueue(t)

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { e.runner.Run(ctx); close(stopped) }()
	e.runner.Wake()
	if id := <-done; id != queued.ID {
		t.Errorf("ran %s, want %s", id, queued.ID)
	}
	cancel()
	<-stopped
	if got := e.run(t, queued.ID); got.Status != store.JobSucceeded {
		t.Errorf("run = %+v, want succeeded", got)
	}
}

// arrive fails the test if what does not happen: ch is not signalled.
func arrive(t *testing.T, ch <-chan string, what string) string {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("%s did not happen", what)
		return ""
	}
}

func (e env) enqueueOf(t *testing.T, jobType, payload string) store.JobRun {
	t.Helper()
	run, err := e.tenant.EnqueueJob(context.Background(), jobType, []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	e.runner.Wake()
	return run
}

func TestAJobDoesNotWaitBehindAnotherQueue(t *testing.T) {
	t.Parallel()
	e := setup(t)
	syncing, release, chatted := make(chan string, 1), make(chan struct{}), make(chan string, 1)
	e.runner.Register("plex.sync", func(_ context.Context, j *Job) error {
		syncing <- j.ID
		<-release
		return nil
	})
	e.runner.Register("chat.turn", func(_ context.Context, j *Job) error { chatted <- j.ID; return nil })
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { e.runner.Run(ctx); close(stopped) }()

	sync := e.enqueueOf(t, "plex.sync", "server")
	arrive(t, syncing, "the sync starting")
	chat := e.enqueueOf(t, "chat.turn", "hello")
	if id := arrive(t, chatted, "the chat turn running while the sync is still at work"); id != chat.ID {
		t.Errorf("ran %s, want the chat turn %s", id, chat.ID)
	}
	if got := e.run(t, sync.ID); got.Status != store.JobRunning {
		t.Errorf("sync = %+v, want still running", got)
	}

	close(release)
	cancel()
	<-stopped // Run returns once the jobs it started have.
	for _, id := range []string{sync.ID, chat.ID} {
		if got := e.run(t, id); got.Status != store.JobSucceeded {
			t.Errorf("run = %+v, want succeeded", got)
		}
	}
}

func TestAQueueRunsOneJobAtATimeInOrder(t *testing.T) {
	t.Parallel()
	e := setup(t)
	var (
		mu      sync.Mutex
		order   = map[string][]string{}
		active  = map[string]int{}
		overlap bool
	)
	release, finished := make(chan struct{}), make(chan string, 16)
	handler := func(wait bool) Handler {
		return func(_ context.Context, j *Job) error {
			mu.Lock()
			active[j.Type]++
			overlap = overlap || active[j.Type] > 1
			order[j.Type] = append(order[j.Type], string(j.Payload))
			mu.Unlock()
			if wait {
				<-release
			}
			mu.Lock()
			active[j.Type]--
			mu.Unlock()
			finished <- j.Type
			return nil
		}
	}
	e.runner.Register("output.apply", handler(true))
	e.runner.Register("output.update", handler(true))
	e.runner.Register("chat.turn", handler(false))
	// Two types share the output queue, so they take turns too.
	for _, payload := range []string{"1", "2", "3"} {
		e.enqueueOf(t, "output.apply", payload)
		e.enqueueOf(t, "output.update", payload)
		e.enqueueOf(t, "chat.turn", payload)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { e.runner.Run(ctx); close(stopped) }()

	// The first output job holds its queue while the chat queue empties,
	// and a chat turn queued after that still runs.
	seen := map[string]int{}
	for seen["chat.turn"] < 3 {
		seen[arrive(t, finished, "a chat turn finishing")]++
	}
	e.enqueueOf(t, "chat.turn", "4")
	for seen["chat.turn"] < 4 {
		seen[arrive(t, finished, "the late chat turn finishing")]++
	}
	mu.Lock()
	outputs := len(order["output.apply"]) + len(order["output.update"])
	mu.Unlock()
	if outputs != 1 {
		t.Errorf("%d output jobs started while the first was still at work, want 1", outputs)
	}

	close(release)
	for seen["output.apply"]+seen["output.update"] < 6 {
		seen[arrive(t, finished, "an output job finishing")]++
	}
	cancel()
	<-stopped
	mu.Lock()
	defer mu.Unlock()
	if overlap {
		t.Error("two jobs of one type ran at once")
	}
	for _, typ := range []string{"output.apply", "output.update", "chat.turn"} {
		if got, want := strings.Join(order[typ], ""), map[bool]string{true: "1234", false: "123"}[typ == "chat.turn"]; got != want {
			t.Errorf("%s ran in order %q, want %q", typ, got, want)
		}
	}
}

func TestRegisterTwicePanics(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.runner.Register("plex.sync", func(context.Context, *Job) error { return nil })
	defer func() {
		if recover() == nil {
			t.Error("second Register did not panic")
		}
	}()
	e.runner.Register("plex.sync", func(context.Context, *Job) error { return nil })
}

func TestEventsFollowRetriesAndFailures(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	broker := events.NewBroker()
	e.runner.opts.Events = broker
	sub := broker.Subscribe(e.tenant.UserID())
	defer sub.Close()
	e.runner.Register("plex.sync", func(context.Context, *Job) error { return errors.New("plex down") })

	run := e.enqueue(t)
	if _, err := e.st.EnqueueInstanceJob(ctx, "plex.sync", nil); err != nil {
		t.Fatal(err)
	}
	e.drain(t)

	// Three attempts: running, queued for retry, running, queued, running,
	// failed. The instance job's attempts reach no one.
	want := []struct {
		status   string
		attempts int
	}{{"running", 1}, {"queued", 1}, {"running", 2}, {"queued", 2}, {"running", 3}, {"failed", 3}}
	for i, w := range want {
		select {
		case ev := <-sub.Events():
			got := ev.(events.Job)
			if got.ID != run.ID || got.Status != w.status || got.Attempts != w.attempts {
				t.Fatalf("event %d = %+v, want %s attempt %d of %s", i, got, w.status, w.attempts, run.ID)
			}
			if i > 0 && got.Error != "plex down" {
				t.Errorf("event %d error = %q, want plex down", i, got.Error)
			}
		default:
			t.Fatalf("event %d missing, want %s", i, w.status)
		}
	}
	select {
	case ev := <-sub.Events():
		t.Fatalf("unexpected extra event %+v", ev)
	default:
	}
}

func TestAttemptsMoveTheJobCounters(t *testing.T) {
	e := setup(t)
	m := metrics.New("dev", metrics.Gauges{}, nil)
	now := t0
	e.runner.opts.Clock = func() time.Time { now = now.Add(2 * time.Second); return now }
	e.runner.opts.Observe = m.ObserveJob
	calls := 0
	e.runner.Register("plex.sync", func(_ context.Context, j *Job) error {
		calls++
		switch {
		case calls == 1:
			return errors.New("plex is restarting")
		case string(j.Payload) == "bad":
			return Permanent(errors.New("connection is gone"))
		}
		return nil
	})
	e.enqueue(t)
	if _, err := e.tenant.EnqueueJob(context.Background(), "plex.sync", []byte("bad")); err != nil {
		t.Fatal(err)
	}
	e.drain(t)

	fams := metricstest.Scrape(t, m.Handler())
	for outcome, want := range map[string]float64{"retried": 1, "succeeded": 1, "failed": 1} {
		if got := metricstest.Value(fams, "mithrandir_jobs_total", map[string]string{"type": "plex.sync", "outcome": outcome}); got != want {
			t.Errorf("mithrandir_jobs_total{outcome=%q} = %v, want %v", outcome, got, want)
		}
	}
	if got := metricstest.Value(fams, "mithrandir_job_duration_seconds", map[string]string{"type": "plex.sync"}); got != 3 {
		t.Errorf("job durations observed = %v, want 3", got)
	}
}

func TestEachAttemptIsASpanParentingTheHandlersSpans(t *testing.T) {
	e := setup(t)
	rec := tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)).Tracer("test")
	e.runner.opts.Tracer = tracer
	e.runner.Register("plex.sync", func(ctx context.Context, _ *Job) error {
		_, span := tracer.Start(ctx, "plex GET")
		span.End()
		return nil
	})
	e.enqueue(t)
	e.drain(t)

	spans := rec.Ended()
	if len(spans) != 2 || spans[0].Name() != "plex GET" || spans[1].Name() != "job plex.sync" {
		t.Fatalf("spans = %v, want plex GET inside job plex.sync", spans)
	}
	if spans[0].Parent().SpanID() != spans[1].SpanContext().SpanID() {
		t.Error("the handler's span is not a child of the job span")
	}
	for _, kv := range spans[1].Attributes() {
		if kv.Key == "job.outcome" && kv.Value.AsString() != "succeeded" {
			t.Errorf("job.outcome = %q, want succeeded", kv.Value.AsString())
		}
	}
}
