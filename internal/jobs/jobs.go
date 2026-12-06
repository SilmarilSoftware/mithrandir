// Package jobs runs background work. Job types register a handler; the
// runner takes queued jobs from the store's goqite queues, runs them, records
// progress and the outcome in job_runs, and retries failures with backoff.
//
// Each kind of job waits on its own queue (store.JobQueue). One job of a
// queue runs at a time, in the order queued, and different queues run side by
// side, so a chat reply does not wait behind a sync (docs/adr/0031).
//
// Production calls Run in a goroutine. Tests call Drain, which runs every
// ready job on the calling goroutine, one at a time whatever its queue, and
// returns when none is ready, so no test waits on a clock.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Job is one attempt at a job run, as a handler sees it.
type Job struct {
	ID, Type string
	// UserID is the owner, or empty for an instance job.
	UserID  string
	Payload []byte
	// Attempt counts from 1.
	Attempt int
	// StartedAt is when this attempt started, by the store's clock.
	StartedAt time.Time

	r *Runner
}

// Progress records how far the job has got, such as items synced out of
// total. It also tells the queue the job is still alive.
func (j *Job) Progress(ctx context.Context, done, total int64) error {
	if err := j.r.st.ReportJobProgress(ctx, j.ID, done, total); err != nil {
		return fmt.Errorf("job %s progress: %w", j.ID, err)
	}
	j.r.publish(ctx, j.ID)
	return nil
}

// Handler does the work of one job type. A returned error fails the attempt;
// wrap it with Permanent when retrying cannot help.
type Handler func(ctx context.Context, j *Job) error

type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// Permanent marks err as one that retrying will not fix, so the run fails at
// once.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err}
}

// Options configures a Runner. Zero values get the defaults noted.
type Options struct {
	Logger *slog.Logger
	// MaxAttempts is how many times a job runs before it fails. Default 3.
	MaxAttempts int
	// Backoff is the wait before the next attempt after attempt n fails.
	// Default 30s × n.
	Backoff func(attempt int) time.Duration
	// PollInterval is how often Run looks for ready jobs when idle. Default 1s.
	PollInterval time.Duration
	// Events, if set, receives the run's state each time a user's job
	// starts, reports progress, is retried or finishes.
	Events *events.Broker
	// Observe, if set, is told each attempt's job type, outcome (succeeded,
	// retried, failed or interrupted) and how long it ran.
	Observe func(jobType, outcome string, d time.Duration)
	// Clock times attempts for Observe. Default time.Now.
	Clock func() time.Time
	// Tracer records a span for each attempt, the parent of the spans its
	// handler starts. Default records nothing.
	Tracer trace.Tracer
}

// Runner runs jobs from the store's queue.
type Runner struct {
	st   *store.Store
	opts Options
	wake chan struct{}

	mu       sync.RWMutex
	handlers map[string]Handler
}

// New returns a runner with no job types registered.
func New(st *store.Store, opts Options) *Runner {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 3
	}
	if opts.Backoff == nil {
		opts.Backoff = func(n int) time.Duration { return time.Duration(n) * 30 * time.Second }
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = time.Second
	}
	if opts.Clock == nil {
		opts.Clock = time.Now
	}
	if opts.Tracer == nil {
		opts.Tracer = noop.NewTracerProvider().Tracer("")
	}
	return &Runner{st: st, opts: opts, wake: make(chan struct{}, 1), handlers: map[string]Handler{}}
}

// Register sets the handler for a job type. Registering a type twice panics,
// since it is a wiring mistake.
func (r *Runner) Register(jobType string, h Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.handlers[jobType]; dup {
		panic("jobs: handler registered twice for " + jobType)
	}
	r.handlers[jobType] = h
}

// Wake tells a running Run to look for jobs now instead of at its next poll.
// Call it after enqueueing.
func (r *Runner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Recover puts jobs a previous process left running back in the queue. Call
// it once at startup, before Run.
func (r *Runner) Recover(ctx context.Context) (int, error) {
	n, err := r.st.RecoverJobs(ctx)
	if err != nil {
		return 0, fmt.Errorf("recover jobs: %w", err)
	}
	if n > 0 {
		r.opts.Logger.Info("recovered interrupted jobs", "count", n)
	}
	return n, nil
}

// Run runs jobs until ctx is done, and returns once the jobs it started have
// returned. Each queue with a ready job gets a goroutine that runs that
// queue's jobs in turn until none is ready. A job cut off by shutdown stays
// running in job_runs, and the next start's Recover queues it again.
func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(r.opts.PollInterval)
	defer ticker.Stop()
	var (
		running sync.WaitGroup
		busy    = map[string]bool{} // queues with a goroutine at work
		idle    = make(chan string) // a queue whose goroutine found nothing more
	)
	defer func() {
		go func() { running.Wait(); close(idle) }()
		for queue := range idle {
			delete(busy, queue)
		}
	}()
	for {
		queues, err := r.st.ReadyJobQueues(ctx)
		if err != nil && ctx.Err() == nil {
			r.opts.Logger.Error("job runner", "err", err)
		}
		for _, queue := range queues {
			if busy[queue] {
				continue
			}
			busy[queue] = true
			running.Go(func() {
				r.drainQueue(ctx, queue)
				idle <- queue
			})
		}
		// A job queued just as its queue went idle is found by the look
		// that follows, since every idle queue causes one.
		select {
		case <-ctx.Done():
			return
		case queue := <-idle:
			delete(busy, queue)
		case <-ticker.C:
		case <-r.wake:
		}
	}
}

// drainQueue runs one queue's ready jobs in turn until none is ready.
func (r *Runner) drainQueue(ctx context.Context, queue string) {
	for ctx.Err() == nil {
		run, ok, err := r.st.ReceiveJobFrom(ctx, queue)
		if err == nil && ok {
			err = r.runJob(ctx, run)
		}
		if err != nil && ctx.Err() == nil {
			r.opts.Logger.Error("job runner", "queue", queue, "err", err)
			// Whatever failed may fail again at once, and going idle
			// makes Run look again at once: wait as an idle runner does.
			pause := time.NewTimer(r.opts.PollInterval)
			select {
			case <-ctx.Done():
			case <-pause.C:
			}
			pause.Stop()
		}
		if err != nil || !ok {
			return
		}
	}
}

// Drain runs ready jobs one at a time on the calling goroutine until none is
// ready, and returns how many attempts it ran. It takes the job that has
// waited longest first, whatever its queue. Retries with no backoff run in
// the same call. Jobs waiting out a backoff are left for later.
func (r *Runner) Drain(ctx context.Context) (int, error) {
	n := 0
	for {
		ran, err := r.RunNext(ctx)
		if err != nil {
			return n, err
		}
		if !ran {
			return n, nil
		}
		n++
	}
}

// RunNext runs the next ready job, if any, and reports whether there was one.
func (r *Runner) RunNext(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	run, ok, err := r.st.ReceiveJob(ctx)
	if err != nil || !ok {
		return false, err
	}
	return true, r.runJob(ctx, run)
}

// runJob runs one attempt of a received job and records how it ended.
func (r *Runner) runJob(ctx context.Context, run store.JobRun) error {
	log := r.opts.Logger.With("job_id", run.ID, "job_type", run.Type, "attempt", run.Attempts)
	ctx, span := r.opts.Tracer.Start(ctx, "job "+run.Type, trace.WithAttributes(
		attribute.String("job.type", run.Type), attribute.Int("job.attempt", run.Attempts)))
	defer span.End()

	r.mu.RLock()
	h := r.handlers[run.Type]
	r.mu.RUnlock()
	// Outcomes are written even if ctx ends meanwhile, so a finished job is
	// never run again.
	wctx := context.WithoutCancel(ctx)
	switch {
	case h == nil:
		log.Error("no handler for job type")
		return r.finish(wctx, run, "no handler registered for job type "+run.Type)
	case run.Attempts > r.opts.MaxAttempts:
		// Only reachable when a job keeps being cut off by restarts.
		return r.finish(wctx, run, fmt.Sprintf("gave up after %d attempts: %s", run.Attempts-1, run.Error))
	}

	r.publishRun(run)
	job := &Job{ID: run.ID, Type: run.Type, UserID: run.UserID, Payload: run.Payload, Attempt: run.Attempts, StartedAt: run.StartedAt, r: r}
	start := r.opts.Clock()
	// The handler's context names the run, so the model calls it makes are
	// recorded as this run's.
	herr := call(store.WithJobRun(ctx, run.ID), h, job)
	observe := func(outcome string) {
		span.SetAttributes(attribute.String("job.outcome", outcome))
		if outcome != "succeeded" {
			span.SetStatus(codes.Error, outcome)
		}
		if r.opts.Observe != nil {
			r.opts.Observe(run.Type, outcome, r.opts.Clock().Sub(start))
		}
	}
	var perm permanentError
	switch {
	case herr == nil:
		log.Info("job succeeded")
		observe("succeeded")
		return r.finish(wctx, run, "")
	case ctx.Err() != nil:
		log.Info("job interrupted by shutdown; it will be recovered on next start")
		observe("interrupted")
		return ctx.Err()
	case errors.As(herr, &perm) || run.Attempts >= r.opts.MaxAttempts:
		log.Error("job failed", "err", herr)
		observe("failed")
		return r.finish(wctx, run, herr.Error())
	default:
		observe("retried")
		delay := r.opts.Backoff(run.Attempts)
		log.Warn("job attempt failed; retrying", "err", herr, "delay", delay)
		if err := r.st.RetryJob(wctx, run.ID, herr.Error(), delay); err != nil {
			return fmt.Errorf("retry job %s: %w", run.ID, err)
		}
		r.publish(wctx, run.ID)
		return nil
	}
}

func (r *Runner) finish(ctx context.Context, run store.JobRun, failure string) error {
	if err := r.st.FinishJob(ctx, run.ID, failure); err != nil {
		return fmt.Errorf("finish job %s: %w", run.ID, err)
	}
	r.publish(ctx, run.ID)
	return nil
}

// publish sends the run's current state to its owner's event streams. An
// instance job, or a runner with no Events, publishes nothing. A failed
// read only costs a live update, so it is logged, not returned.
func (r *Runner) publish(ctx context.Context, id string) {
	if r.opts.Events == nil {
		return
	}
	run, err := r.st.JobRunByID(ctx, id)
	if err != nil {
		r.opts.Logger.Warn("read job run for event", "job_id", id, "err", err)
		return
	}
	r.publishRun(run)
}

func (r *Runner) publishRun(run store.JobRun) {
	r.opts.Events.Publish(run.UserID, events.Job{
		ID: run.ID, Type: run.Type, Status: string(run.Status), Attempts: run.Attempts,
		ProgressDone: run.ProgressDone, ProgressTotal: run.ProgressTotal, Error: run.Error,
		Trigger: events.TriggerOf(run.Scheduled),
	})
}

// call runs h, turning a panic into an error so one bad job cannot stop the
// runner.
func call(ctx context.Context, h Handler, j *Job) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("job panicked: %v", p)
		}
	}()
	return h(ctx, j)
}
