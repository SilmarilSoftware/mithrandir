package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"maragu.dev/goqite"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// JobStatus is where a job run is in its life.
type JobStatus string

// Job statuses. queued and running are live; succeeded and failed are final.
const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobFailed    JobStatus = "failed"
)

const (
	// JobVisibility is how long a received job stays hidden from other
	// receivers. Progress reports extend it, so a job that reports progress
	// more often than this is never delivered twice.
	JobVisibility = 5 * time.Minute
	// The runner counts attempts in job_runs; goqite's own receive limit only
	// stops a message that something keeps receiving and never finishes.
	jobMaxReceive = 100
)

// JobRun is one background job and its recorded history. UserID is empty for
// an instance job no user owns. Queue is the queue it waits its turn on.
type JobRun struct {
	ID, UserID, Type string
	Queue            string
	Status           JobStatus
	Payload          []byte
	Attempts         int
	ProgressDone     int64
	ProgressTotal    int64
	Error            string
	// Scheduled is true for a job Mithrandir queued on its own rather than
	// at a person's request: a sync the schedule or a Plex webhook queued,
	// or an auto-categorization a sync or a first index queued.
	Scheduled             bool
	CreatedAt, UpdatedAt  time.Time
	StartedAt, FinishedAt time.Time // zero until set
}

// JobQueue returns the queue jobs of a type wait on: the type up to its first
// dot, so "plex.sync" is on "plex" and every "output." type shares "output".
// One job of a queue runs at a time, in the order queued; different queues
// run side by side.
func JobQueue(jobType string) string {
	queue, _, _ := strings.Cut(jobType, ".")
	return queue
}

// jobQueue returns goqite's handle on one queue. It holds no state of its
// own, so making one per call costs nothing.
func (s *Store) jobQueue(name string) *goqite.Queue {
	return goqite.New(goqite.NewOpts{DB: s.db, Name: name, MaxReceive: jobMaxReceive, Timeout: JobVisibility})
}

// EnqueueJob records a queued job owned by this user and puts it on the queue,
// in one transaction.
func (t *Tenant) EnqueueJob(ctx context.Context, jobType string, payload []byte) (JobRun, error) {
	run, _, err := t.s.enqueueJob(ctx, jobType, nil, t.insertJobRun(ctx, jobType, payload, false))
	return run, err
}

// EnqueueJobOnce queues a job like EnqueueJob unless this user already has a
// queued or running job of the same type with the same payload. Then it
// returns that run and created is false. The check and the insert share one
// write transaction, so two callers cannot both create one.
func (t *Tenant) EnqueueJobOnce(ctx context.Context, jobType string, payload []byte) (run JobRun, created bool, err error) {
	return t.enqueueJobOnce(ctx, jobType, payload, false)
}

// EnqueueScheduledJobOnce is EnqueueJobOnce for a job Mithrandir queues on
// its own; the run records that it was scheduled (see JobRun.Scheduled).
func (t *Tenant) EnqueueScheduledJobOnce(ctx context.Context, jobType string, payload []byte) (run JobRun, created bool, err error) {
	return t.enqueueJobOnce(ctx, jobType, payload, true)
}

// EnqueueJobOnceUnless queues a job like EnqueueJobOnce, but returns
// ErrJobBlocked instead while this user has a queued or running job of one
// of the blocking types with the same payload. The checks and the insert
// share one write transaction, so a blocking job queued at the same moment
// cannot slip in between them.
func (t *Tenant) EnqueueJobOnceUnless(ctx context.Context, jobType string, payload []byte, blocking ...string) (run JobRun, created bool, err error) {
	return t.s.enqueueJob(ctx, jobType, t.activeJobRun(ctx, jobType, payload, blocking), t.insertJobRun(ctx, jobType, payload, false))
}

// EnqueueJobUnlessQueued queues a job like EnqueueJobOnce, except that only
// a job still waiting to start stands in for it. One that is already running
// does not: it may have read its data before the change the caller wants
// picked up, so a new one is queued behind it.
func (t *Tenant) EnqueueJobUnlessQueued(ctx context.Context, jobType string, payload []byte) (run JobRun, created bool, err error) {
	return t.enqueueJobUnlessQueued(ctx, jobType, payload, false)
}

// EnqueueScheduledJobUnlessQueued is EnqueueJobUnlessQueued for a job
// Mithrandir queues on its own; the run records that it was scheduled.
func (t *Tenant) EnqueueScheduledJobUnlessQueued(ctx context.Context, jobType string, payload []byte) (run JobRun, created bool, err error) {
	return t.enqueueJobUnlessQueued(ctx, jobType, payload, true)
}

func (t *Tenant) enqueueJobUnlessQueued(ctx context.Context, jobType string, payload []byte, scheduled bool) (JobRun, bool, error) {
	waiting := func(q *db.Queries) (string, error) {
		row, err := q.GetQueuedTenantJobRun(ctx, db.GetQueuedTenantJobRunParams{
			UserID: nullString(t.userID), Type: jobType, Payload: nonNil(payload),
		})
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("find queued job run: %w", err)
		}
		return row.ID, nil
	}
	return t.s.enqueueJob(ctx, jobType, waiting, t.insertJobRun(ctx, jobType, payload, scheduled))
}

func (t *Tenant) enqueueJobOnce(ctx context.Context, jobType string, payload []byte, scheduled bool) (JobRun, bool, error) {
	return t.s.enqueueJob(ctx, jobType, t.activeJobRun(ctx, jobType, payload, nil), t.insertJobRun(ctx, jobType, payload, scheduled))
}

// activeJobRun returns the check enqueueJob runs inside its transaction. It
// fails with ErrJobBlocked while this user has a queued or running job of
// one of the blocking types with the payload, and otherwise returns the ID
// of such a job of jobType, or "" if there is none.
func (t *Tenant) activeJobRun(ctx context.Context, jobType string, payload []byte, blocking []string) func(q *db.Queries) (string, error) {
	find := func(q *db.Queries, typ string) (string, error) {
		row, err := q.GetActiveTenantJobRun(ctx, db.GetActiveTenantJobRunParams{
			UserID: nullString(t.userID), Type: typ, Payload: nonNil(payload),
		})
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("find active job run: %w", err)
		}
		return row.ID, nil
	}
	return func(q *db.Queries) (string, error) {
		for _, typ := range blocking {
			id, err := find(q, typ)
			if err != nil {
				return "", err
			}
			if id != "" {
				return "", &JobBlockedError{Type: typ}
			}
		}
		return find(q, jobType)
	}
}

func (t *Tenant) insertJobRun(ctx context.Context, jobType string, payload []byte, scheduled bool) func(q *db.Queries, id, messageID string) error {
	return func(q *db.Queries, id, messageID string) error {
		n, err := q.CreateTenantJobRun(ctx, db.CreateTenantJobRunParams{
			ID: id, Type: jobType, Queue: JobQueue(jobType), MessageID: messageID, Payload: nonNil(payload),
			Now: t.s.nowMillis(), UserID: t.userID, Scheduled: boolInt(scheduled),
		})
		return rowsOrNotFound("create job run", n, err)
	}
}

// EnqueueInstanceJob records a queued job that no user owns, such as a
// scheduled sweep, and puts it on the queue.
func (s *Store) EnqueueInstanceJob(ctx context.Context, jobType string, payload []byte) (JobRun, error) {
	run, _, err := s.enqueueJob(ctx, jobType, nil, func(q *db.Queries, id, messageID string) error {
		err := q.CreateInstanceJobRun(ctx, db.CreateInstanceJobRunParams{
			ID: id, Type: jobType, Queue: JobQueue(jobType), MessageID: messageID, Payload: nonNil(payload), Now: s.nowMillis(),
		})
		if err != nil {
			return fmt.Errorf("create job run: %w", err)
		}
		return nil
	})
	return run, err
}

// enqueueJob queues a new job in one transaction. If active is set and
// returns a run ID, nothing is queued and that run is returned instead.
func (s *Store) enqueueJob(ctx context.Context, jobType string, active func(q *db.Queries) (string, error), insert func(q *db.Queries, id, messageID string) error) (JobRun, bool, error) {
	if jobType == "" {
		return JobRun{}, false, errors.New("enqueue job: empty type")
	}
	id := s.newID()
	created := true
	err := s.inTx(ctx, func(tx *sql.Tx, q *db.Queries) error {
		if active != nil {
			existing, err := active(q)
			if err != nil {
				return err
			}
			if existing != "" {
				id, created = existing, false
				return nil
			}
		}
		msgID, err := s.jobQueue(JobQueue(jobType)).SendAndGetIDTx(ctx, tx, goqite.Message{Body: []byte(id)})
		if err != nil {
			return fmt.Errorf("enqueue job: %w", err)
		}
		return insert(q, id, string(msgID))
	})
	if err != nil {
		return JobRun{}, false, err
	}
	run, err := s.jobRun(ctx, id)
	return run, created, err
}

// JobRun returns one of this user's job runs.
func (t *Tenant) JobRun(ctx context.Context, id string) (JobRun, error) {
	row, err := t.s.q.GetTenantJobRun(ctx, db.GetTenantJobRunParams{ID: id, UserID: nullString(t.userID)})
	if err != nil {
		return JobRun{}, notFound("job run", err)
	}
	return jobRunFromRow(row), nil
}

// JobRuns returns this user's most recent job runs, newest first.
func (t *Tenant) JobRuns(ctx context.Context, limit int) ([]JobRun, error) {
	rows, err := t.s.q.ListTenantJobRuns(ctx, db.ListTenantJobRunsParams{UserID: nullString(t.userID), Lim: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("list job runs: %w", err)
	}
	runs := make([]JobRun, 0, len(rows))
	for _, r := range rows {
		runs = append(runs, jobRunFromRow(r))
	}
	return runs, nil
}

// The methods below are for the job runner in internal/jobs, which works on
// runs of every owner by ID. Nothing on a request path calls them.

// ReadyJobQueues returns the queues that have a job ready to run, the one
// whose ready job has waited longest first.
func (s *Store) ReadyJobQueues(ctx context.Context) ([]string, error) {
	queues, err := s.q.ListReadyJobQueues(ctx, jobMaxReceive)
	if err != nil {
		return nil, fmt.Errorf("list ready job queues: %w", err)
	}
	return queues, nil
}

// ReceiveJob takes the ready job that has waited longest, whatever its
// queue, as ReceiveJobFrom does. It is for a caller that runs every queue in
// turn, such as the runner's Drain.
func (s *Store) ReceiveJob(ctx context.Context) (run JobRun, ok bool, err error) {
	queues, err := s.ReadyJobQueues(ctx)
	if err != nil {
		return JobRun{}, false, err
	}
	for _, queue := range queues {
		if run, ok, err = s.ReceiveJobFrom(ctx, queue); err != nil || ok {
			return run, ok, err
		}
	}
	return JobRun{}, false, nil
}

// ReceiveJobFrom takes the next job off one queue, marks its run running and
// counts the attempt. ok is false when the queue has no job ready.
func (s *Store) ReceiveJobFrom(ctx context.Context, queue string) (run JobRun, ok bool, err error) {
	jobs := s.jobQueue(queue)
	for {
		msg, err := jobs.Receive(ctx)
		if err != nil {
			return JobRun{}, false, fmt.Errorf("receive job: %w", err)
		}
		if msg == nil {
			return JobRun{}, false, nil
		}
		row, err := s.q.StartJobRun(ctx, db.StartJobRunParams{
			StartedAt: sql.NullInt64{Int64: s.nowMillis(), Valid: true}, ID: string(msg.Body),
		})
		if errors.Is(err, sql.ErrNoRows) {
			// The run is gone or already final: drop the stray message.
			if err := jobs.Delete(ctx, msg.ID); err != nil {
				return JobRun{}, false, fmt.Errorf("drop job message: %w", err)
			}
			continue
		}
		if err != nil {
			return JobRun{}, false, fmt.Errorf("start job run: %w", err)
		}
		return jobRunFromRow(row), true, nil
	}
}

// ReportJobProgress records a running job's progress and keeps it hidden
// from other receivers for another JobVisibility.
func (s *Store) ReportJobProgress(ctx context.Context, id string, done, total int64) error {
	if done < 0 || total < 0 {
		return fmt.Errorf("report job progress: negative progress %d/%d", done, total)
	}
	return s.inTx(ctx, func(tx *sql.Tx, q *db.Queries) error {
		msg, err := q.UpdateJobRunProgress(ctx, db.UpdateJobRunProgressParams{Done: done, Total: total, Now: s.nowMillis(), ID: id})
		if err != nil {
			return notFound("report job progress", err)
		}
		if err := s.jobQueue(msg.Queue).ExtendTx(ctx, tx, goqite.ID(msg.MessageID), JobVisibility); err != nil {
			return fmt.Errorf("extend job: %w", err)
		}
		return nil
	})
}

// FinishJob marks a run succeeded, or failed with the given error when
// failure is not empty, and removes its message from the queue.
func (s *Store) FinishJob(ctx context.Context, id, failure string) error {
	status := JobSucceeded
	if failure != "" {
		status = JobFailed
	}
	err := s.inTx(ctx, func(tx *sql.Tx, q *db.Queries) error {
		msg, err := q.FinishJobRun(ctx, db.FinishJobRunParams{
			Status: string(status), Error: failure, FinishedAt: sql.NullInt64{Int64: s.nowMillis(), Valid: true}, ID: id,
		})
		if err != nil {
			return notFound("finish job run", err)
		}
		if err := s.jobQueue(msg.Queue).DeleteTx(ctx, tx, goqite.ID(msg.MessageID)); err != nil {
			return fmt.Errorf("delete job message: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	// A sync or an index leaves most of its writes in the log.
	s.checkpointPast(ctx, s.jobLogLimit)
	return nil
}

// RetryJob puts a running job back in the queue after delay, keeping the
// error from the attempt that failed.
func (s *Store) RetryJob(ctx context.Context, id, failure string, delay time.Duration) error {
	return s.inTx(ctx, func(tx *sql.Tx, q *db.Queries) error {
		return s.requeue(ctx, tx, q, id, failure, delay)
	})
}

// RecoverJobs puts every job left running by a previous process back in the
// queue, ready at once, and returns how many it found. Call it at startup,
// before the runner starts.
func (s *Store) RecoverJobs(ctx context.Context) (int, error) {
	var n int
	err := s.inTx(ctx, func(tx *sql.Tx, q *db.Queries) error {
		rows, err := q.ListRunningJobRuns(ctx)
		if err != nil {
			return fmt.Errorf("list running jobs: %w", err)
		}
		for _, r := range rows {
			if err := s.requeue(ctx, tx, q, r.ID, "interrupted by a restart", 0); err != nil {
				return err
			}
		}
		n = len(rows)
		return nil
	})
	return n, err
}

func (s *Store) requeue(ctx context.Context, tx *sql.Tx, q *db.Queries, id, failure string, delay time.Duration) error {
	msg, err := q.RequeueJobRun(ctx, db.RequeueJobRunParams{Error: failure, Now: s.nowMillis(), ID: id})
	if err != nil {
		return notFound("requeue job run", err)
	}
	if err := s.jobQueue(msg.Queue).ExtendTx(ctx, tx, goqite.ID(msg.MessageID), delay); err != nil {
		return fmt.Errorf("requeue job message: %w", err)
	}
	return nil
}

// JobRunByID returns any job run, whatever its owner. It is for the runner
// and tests, never for a request.
func (s *Store) JobRunByID(ctx context.Context, id string) (JobRun, error) { return s.jobRun(ctx, id) }

func (s *Store) jobRun(ctx context.Context, id string) (JobRun, error) {
	row, err := s.q.GetJobRun(ctx, id)
	if err != nil {
		return JobRun{}, notFound("job run", err)
	}
	return jobRunFromRow(row), nil
}

// inReadTx runs fn in one read-only transaction on a read connection, so its
// reads see one snapshot. It never waits on a writer.
func (s *Store) inReadTx(ctx context.Context, fn func(q *db.Queries) error) error {
	tx, err := s.rdb.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if s.onQuery != nil {
		return fn(db.New(countingDB{DBTX: tx, onQuery: s.onQuery}))
	}
	return fn(s.q.WithTx(tx))
}

// inTx runs fn in one write transaction, committing when it returns nil. It
// waits for the write connection first, behind any write already running.
// fn must use q for its statements: another write started inside fn would
// wait for this one forever.
func (s *Store) inTx(ctx context.Context, fn func(tx *sql.Tx, q *db.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	if err := fn(tx, s.q.WithTx(tx)); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	s.checkpointPast(ctx, s.logLimit)
	return nil
}

func jobRunFromRow(r db.JobRun) JobRun {
	run := JobRun{
		ID: r.ID, UserID: r.UserID.String, Type: r.Type, Queue: r.Queue, Status: JobStatus(r.Status), Payload: r.Payload,
		Attempts: int(r.Attempts), ProgressDone: r.ProgressDone, ProgressTotal: r.ProgressTotal, Error: r.Error,
		Scheduled: r.Scheduled == 1, CreatedAt: fromMillis(r.CreatedAt), UpdatedAt: fromMillis(r.UpdatedAt),
	}
	if r.StartedAt.Valid {
		run.StartedAt = fromMillis(r.StartedAt.Int64)
	}
	if r.FinishedAt.Valid {
		run.FinishedAt = fromMillis(r.FinishedAt.Int64)
	}
	return run
}

func nonNil(b []byte) []byte {
	if b == nil {
		return []byte{}
	}
	return b
}

// ActiveJobRun returns this user's queued or running job of jobType with
// payload, or ErrNotFound if there is none.
func (t *Tenant) ActiveJobRun(ctx context.Context, jobType string, payload []byte) (JobRun, error) {
	row, err := t.s.q.GetActiveTenantJobRun(ctx, db.GetActiveTenantJobRunParams{
		UserID: nullString(t.userID), Type: jobType, Payload: nonNil(payload),
	})
	if err != nil {
		return JobRun{}, notFound("active job run", err)
	}
	return jobRunFromRow(row), nil
}

// LatestJobRun returns this user's most recently queued job of jobType with
// payload, whatever its status, or ErrNotFound if there is none.
func (t *Tenant) LatestJobRun(ctx context.Context, jobType string, payload []byte) (JobRun, error) {
	row, err := t.s.q.GetLatestTenantJobRun(ctx, db.GetLatestTenantJobRunParams{
		UserID: nullString(t.userID), Type: jobType, Payload: nonNil(payload),
	})
	if err != nil {
		return JobRun{}, notFound("latest job run", err)
	}
	return jobRunFromRow(row), nil
}

// ConnectionSync is one connection as the sync schedule sees it.
type ConnectionSync struct {
	UserID, ConnectionID string
	// LastFinished is when a sync of it last finished, zero if none has.
	LastFinished time.Time
	// Active is whether a sync of it is queued or running.
	Active bool
}

// ConnectionSyncs returns every live user's connections with their latest
// finished and active jobs of jobType, whose payload is the connection ID.
// It is for the sync schedule, never for a request: the schedule queues each
// sync through the owner's Tenant.
func (s *Store) ConnectionSyncs(ctx context.Context, jobType string) ([]ConnectionSync, error) {
	rows, err := s.q.ListConnectionSyncs(ctx, jobType)
	if err != nil {
		return nil, fmt.Errorf("list connection syncs: %w", err)
	}
	out := make([]ConnectionSync, 0, len(rows))
	for _, r := range rows {
		c := ConnectionSync{UserID: r.UserID, ConnectionID: r.ConnectionID, Active: r.Active == 1}
		if r.LastFinishedAt > 0 {
			c.LastFinished = fromMillis(r.LastFinishedAt)
		}
		out = append(out, c)
	}
	return out, nil
}
