package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func countMessages(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(context.Background(), "SELECT count(*) FROM goqite").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEnqueueJobRecordsAQueuedRun(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	u, tn := mustUser(t, s, "plex-a", RoleAdmin)

	run, err := tn.EnqueueJob(ctx, "plex.sync", []byte(`{"server":"s1"}`))
	if err != nil {
		t.Fatalf("EnqueueJob: %v", err)
	}
	if run.UserID != u.ID || run.Type != "plex.sync" || run.Status != JobQueued || run.Attempts != 0 ||
		string(run.Payload) != `{"server":"s1"}` || !run.CreatedAt.Equal(t0) || !run.StartedAt.IsZero() {
		t.Errorf("EnqueueJob = %+v", run)
	}
	if n := countMessages(t, s); n != 1 {
		t.Errorf("queue holds %d messages, want 1", n)
	}
	if _, err := tn.EnqueueJob(ctx, "", nil); err == nil {
		t.Error("EnqueueJob with an empty type succeeded")
	}

	inst, err := s.EnqueueInstanceJob(ctx, "index.sweep", nil)
	if err != nil || inst.UserID != "" || inst.Status != JobQueued {
		t.Errorf("EnqueueInstanceJob = %+v, %v", inst, err)
	}
}

func TestJobRunsAreScopedToTheirOwner(t *testing.T) {
	t.Parallel()
	s, now := openIdentity(t)
	ctx := context.Background()
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	b, bt := mustUser(t, s, "plex-b", RoleMember)

	first, err := a.EnqueueJob(ctx, "plex.sync", nil)
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Second)
	second, err := a.EnqueueJob(ctx, "index.library", nil)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := s.EnqueueInstanceJob(ctx, "index.sweep", nil)
	if err != nil {
		t.Fatal(err)
	}

	runs, err := a.JobRuns(ctx, 10)
	if err != nil || len(runs) != 2 || runs[0].ID != second.ID || runs[1].ID != first.ID {
		t.Errorf("JobRuns = %+v, %v; want newest first", runs, err)
	}
	if runs, _ := a.JobRuns(ctx, 1); len(runs) != 1 {
		t.Errorf("JobRuns(limit 1) returned %d runs", len(runs))
	}
	if got, err := a.JobRun(ctx, first.ID); err != nil || got.ID != first.ID {
		t.Errorf("JobRun(own) = %+v, %v", got, err)
	}
	for _, id := range []string{first.ID, inst.ID, "missing"} {
		if _, err := bt.JobRun(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("other user's JobRun(%s) error = %v, want ErrNotFound", id, err)
		}
	}
	if runs, err := bt.JobRuns(ctx, 10); err != nil || len(runs) != 0 {
		t.Errorf("other user's JobRuns = %+v, %v", runs, err)
	}

	if err := s.DisableUser(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := bt.EnqueueJob(ctx, "plex.sync", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("EnqueueJob for a disabled user error = %v, want ErrNotFound", err)
	}
	if n := countMessages(t, s); n != 3 {
		t.Errorf("queue holds %d messages, want 3 (the refused job must not leave one)", n)
	}
}

func TestJobLifecycle(t *testing.T) {
	t.Parallel()
	s, now := openIdentity(t)
	ctx := context.Background()
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	queued, err := tn.EnqueueJob(ctx, "plex.sync", nil)
	if err != nil {
		t.Fatal(err)
	}

	*now = now.Add(time.Second)
	run, ok, err := s.ReceiveJob(ctx)
	if err != nil || !ok || run.ID != queued.ID || run.Status != JobRunning || run.Attempts != 1 || !run.StartedAt.Equal(*now) {
		t.Fatalf("ReceiveJob = %+v, %v, %v", run, ok, err)
	}
	if _, ok, err := s.ReceiveJob(ctx); ok || err != nil {
		t.Errorf("second ReceiveJob = %v, %v; want nothing while the job is running", ok, err)
	}

	if err := s.ReportJobProgress(ctx, run.ID, 4, 10); err != nil {
		t.Fatalf("ReportJobProgress: %v", err)
	}
	if err := s.ReportJobProgress(ctx, run.ID, -1, 10); err == nil {
		t.Error("negative progress accepted")
	}
	if got, _ := tn.JobRun(ctx, run.ID); got.ProgressDone != 4 || got.ProgressTotal != 10 {
		t.Errorf("progress = %d/%d, want 4/10", got.ProgressDone, got.ProgressTotal)
	}

	// A retry with no delay is ready again at once and keeps the error.
	if err := s.RetryJob(ctx, run.ID, "plex said 503", 0); err != nil {
		t.Fatalf("RetryJob: %v", err)
	}
	if got, _ := tn.JobRun(ctx, run.ID); got.Status != JobQueued || got.Error != "plex said 503" {
		t.Errorf("after RetryJob = %+v", got)
	}
	run, ok, err = s.ReceiveJob(ctx)
	if err != nil || !ok || run.Attempts != 2 {
		t.Fatalf("ReceiveJob after retry = %+v, %v, %v", run, ok, err)
	}

	*now = now.Add(time.Second)
	if err := s.FinishJob(ctx, run.ID, ""); err != nil {
		t.Fatalf("FinishJob: %v", err)
	}
	got, _ := tn.JobRun(ctx, run.ID)
	if got.Status != JobSucceeded || !got.FinishedAt.Equal(*now) {
		t.Errorf("after FinishJob = %+v", got)
	}
	if n := countMessages(t, s); n != 0 {
		t.Errorf("queue holds %d messages after finish, want 0", n)
	}
	if err := s.FinishJob(ctx, run.ID, "again"); !errors.Is(err, ErrNotFound) {
		t.Errorf("finishing a finished job error = %v, want ErrNotFound", err)
	}
	if err := s.ReportJobProgress(ctx, run.ID, 1, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("progress on a finished job error = %v, want ErrNotFound", err)
	}
}

func TestFinishJobWithAFailure(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	queued, _ := tn.EnqueueJob(ctx, "plex.sync", nil)
	if _, _, err := s.ReceiveJob(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishJob(ctx, queued.ID, "token rejected"); err != nil {
		t.Fatal(err)
	}
	if got, _ := tn.JobRun(ctx, queued.ID); got.Status != JobFailed || got.Error != "token rejected" || got.FinishedAt.IsZero() {
		t.Errorf("failed run = %+v", got)
	}
}

func TestRecoverJobsRequeuesRunningJobs(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	interrupted, _ := tn.EnqueueJob(ctx, "plex.sync", nil)
	if _, _, err := s.ReceiveJob(ctx); err != nil {
		t.Fatal(err)
	}
	waiting, _ := tn.EnqueueJob(ctx, "index.library", nil)

	n, err := s.RecoverJobs(ctx)
	if err != nil || n != 1 {
		t.Fatalf("RecoverJobs = %d, %v; want 1", n, err)
	}
	got, _ := tn.JobRun(ctx, interrupted.ID)
	if got.Status != JobQueued || got.Error != "interrupted by a restart" {
		t.Errorf("recovered run = %+v", got)
	}
	// Both are ready now, without waiting out the visibility timeout.
	seen := map[string]bool{}
	for {
		run, ok, err := s.ReceiveJob(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		seen[run.ID] = true
	}
	if !seen[interrupted.ID] || !seen[waiting.ID] || len(seen) != 2 {
		t.Errorf("received %v after recovery, want both jobs", seen)
	}
	if n, _ := s.RecoverJobs(ctx); n != 2 {
		t.Errorf("second RecoverJobs = %d, want 2", n)
	}
}

func TestReceiveJobDropsMessagesWithoutALiveRun(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	u, tn := mustUser(t, s, "plex-a", RoleAdmin)
	if _, err := tn.EnqueueJob(ctx, "plex.sync", nil); err != nil {
		t.Fatal(err)
	}
	// Deleting the user cascades to its runs but not to goqite's table.
	if _, err := s.db.ExecContext(ctx, "DELETE FROM users WHERE id = ?", u.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.ReceiveJob(ctx); ok || err != nil {
		t.Errorf("ReceiveJob = %v, %v; want nothing", ok, err)
	}
	if n := countMessages(t, s); n != 0 {
		t.Errorf("queue holds %d messages, want the stray one dropped", n)
	}
}

func TestConnectionSyncs(t *testing.T) {
	t.Parallel()
	s, now := openIdentity(t)
	ctx := context.Background()
	a, at := mustUser(t, s, "plex-a", RoleAdmin)
	b, bt := mustUser(t, s, "plex-b", RoleMember)
	c, ct := mustUser(t, s, "plex-c", RoleMember)
	mustConnection(t, at, "conn-never")
	mustConnection(t, at, "conn-done")
	mustConnection(t, bt, "conn-active")
	mustConnection(t, ct, "conn-disabled")

	// conn-done synced once by hand, then by the schedule; the second run's
	// finish time counts. Another type's job is ignored.
	for _, scheduled := range []bool{false, true} {
		enqueue := at.EnqueueJobOnce
		if scheduled {
			enqueue = at.EnqueueScheduledJobOnce
		}
		run, created, err := enqueue(ctx, "plex.sync", []byte("conn-done"))
		if err != nil || !created || run.Scheduled != scheduled {
			t.Fatalf("enqueue scheduled=%v = %+v, %v, %v", scheduled, run, created, err)
		}
		if _, _, err := s.ReceiveJob(ctx); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(time.Minute)
		if err := s.FinishJob(ctx, run.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	finished := *now
	if _, err := at.EnqueueJob(ctx, "index.library", []byte("conn-never")); err != nil {
		t.Fatal(err)
	}
	if _, err := bt.EnqueueJob(ctx, "plex.sync", []byte("conn-active")); err != nil {
		t.Fatal(err)
	}
	if err := s.DisableUser(ctx, c.ID); err != nil {
		t.Fatal(err)
	}

	got, err := s.ConnectionSyncs(ctx, "plex.sync")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]ConnectionSync{
		"conn-never":  {UserID: a.ID, ConnectionID: "conn-never"},
		"conn-done":   {UserID: a.ID, ConnectionID: "conn-done", LastFinished: finished},
		"conn-active": {UserID: b.ID, ConnectionID: "conn-active", Active: true},
	}
	if len(got) != len(want) {
		t.Fatalf("ConnectionSyncs = %+v, want %d connections (a disabled user's are left out)", got, len(want))
	}
	for _, g := range got {
		w := want[g.ConnectionID]
		if g.UserID != w.UserID || g.Active != w.Active || !g.LastFinished.Equal(w.LastFinished) {
			t.Errorf("ConnectionSyncs %s = %+v, want %+v", g.ConnectionID, g, w)
		}
	}
}

func TestJobQueue(t *testing.T) {
	t.Parallel()
	for jobType, want := range map[string]string{
		"plex.sync": "plex", "index.library": "index", "proposals.categorize": "proposals", "chat.turn": "chat",
		"output.apply": "output", "output.resync": "output", "outputs.new_media": "outputs", "sweep": "sweep", "a.b.c": "a",
	} {
		if got := JobQueue(jobType); got != want {
			t.Errorf("JobQueue(%q) = %q, want %q", jobType, got, want)
		}
	}
}

func TestJobsWaitOnTheQueueOfTheirType(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	if queues, err := s.ReadyJobQueues(ctx); err != nil || len(queues) != 0 {
		t.Fatalf("ReadyJobQueues with nothing queued = %v, %v", queues, err)
	}
	sync, _ := tn.EnqueueJob(ctx, "plex.sync", nil)
	apply, _ := tn.EnqueueJob(ctx, "output.apply", nil)
	update, _ := tn.EnqueueJob(ctx, "output.update", nil)
	sweep, err := s.EnqueueInstanceJob(ctx, "sweep", nil)
	if err != nil || sync.Queue != "plex" || apply.Queue != "output" || update.Queue != "output" || sweep.Queue != "sweep" {
		t.Fatalf("queues = %q %q %q %q (%v), want plex, output, output, sweep", sync.Queue, apply.Queue, update.Queue, sweep.Queue, err)
	}
	// The queue whose job has waited longest comes first.
	if queues, err := s.ReadyJobQueues(ctx); err != nil || !slices.Equal(queues, []string{"plex", "output", "sweep"}) {
		t.Fatalf("ReadyJobQueues = %v, %v; want plex, output, sweep", queues, err)
	}

	// A queue hands out its own jobs, in the order queued, and no other's.
	for _, want := range []JobRun{apply, update} {
		if got, ok, err := s.ReceiveJobFrom(ctx, "output"); err != nil || !ok || got.ID != want.ID {
			t.Fatalf("ReceiveJobFrom(output) = %+v, %v, %v; want %s", got, ok, err, want.ID)
		}
	}
	if _, ok, err := s.ReceiveJobFrom(ctx, "output"); ok || err != nil {
		t.Errorf("a third ReceiveJobFrom(output) = %v, %v; want nothing", ok, err)
	}
	if queues, _ := s.ReadyJobQueues(ctx); !slices.Equal(queues, []string{"plex", "sweep"}) {
		t.Errorf("ReadyJobQueues with the output jobs running = %v, want plex and sweep", queues)
	}

	// Progress, a retry and the end each find the message on its own queue.
	if err := s.ReportJobProgress(ctx, apply.ID, 1, 2); err != nil {
		t.Error(err)
	}
	if err := s.RetryJob(ctx, update.ID, "plex said 503", 0); err != nil {
		t.Error(err)
	}
	if got, ok, err := s.ReceiveJobFrom(ctx, "output"); err != nil || !ok || got.ID != update.ID || got.Attempts != 2 {
		t.Errorf("after a retry ReceiveJobFrom(output) = %+v, %v, %v; want the update again", got, ok, err)
	}
	before := countMessages(t, s)
	if err := s.FinishJob(ctx, apply.ID, ""); err != nil {
		t.Error(err)
	}
	if n := countMessages(t, s); n != before-1 {
		t.Errorf("queue holds %d messages after a job finished, want %d", n, before-1)
	}
	// ReceiveJob takes whatever has waited longest.
	if got, ok, err := s.ReceiveJob(ctx); err != nil || !ok || got.ID != sync.ID {
		t.Errorf("ReceiveJob = %+v, %v, %v; want the sync", got, ok, err)
	}
}

func TestRecoverJobsCoversEveryQueue(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	_, tn := mustUser(t, s, "plex-a", RoleAdmin)
	want := map[string]string{}
	for _, jobType := range []string{"plex.sync", "chat.turn", "index.library", "outputs.new_media"} {
		run, err := tn.EnqueueJob(ctx, jobType, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok, err := s.ReceiveJobFrom(ctx, run.Queue); err != nil || !ok {
			t.Fatalf("ReceiveJobFrom(%s) = %v, %v", run.Queue, ok, err)
		}
		want[run.Queue] = run.ID
	}
	if queues, _ := s.ReadyJobQueues(ctx); len(queues) != 0 {
		t.Fatalf("ReadyJobQueues with every job running = %v, want none", queues)
	}
	if n, err := s.RecoverJobs(ctx); err != nil || n != len(want) {
		t.Fatalf("RecoverJobs = %d, %v; want %d", n, err, len(want))
	}
	for queue, id := range want {
		if got, ok, err := s.ReceiveJobFrom(ctx, queue); err != nil || !ok || got.ID != id || got.Attempts != 2 {
			t.Errorf("after recovery ReceiveJobFrom(%s) = %+v, %v, %v; want %s again", queue, got, ok, err, id)
		}
	}
}

func TestEnqueueJobUnlessQueued(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	lib := []byte("library-1")

	first, created, err := a.EnqueueJobUnlessQueued(ctx, "index.library", lib)
	if err != nil || !created {
		t.Fatalf("first = %+v, %v, %v; want created", first, created, err)
	}
	if again, created, err := a.EnqueueJobUnlessQueued(ctx, "index.library", lib); err != nil || created || again.ID != first.ID {
		t.Errorf("while one waits = %+v, %v, %v; want the waiting one", again, created, err)
	}
	if other, created, err := a.EnqueueJobUnlessQueued(ctx, "index.library", []byte("library-2")); err != nil || !created || other.ID == first.ID {
		t.Errorf("another payload = %+v, %v, %v; want its own job", other, created, err)
	}
	if theirs, created, err := b.EnqueueJobUnlessQueued(ctx, "index.library", lib); err != nil || !created || theirs.ID == first.ID {
		t.Errorf("another user = %+v, %v, %v; want their own job", theirs, created, err)
	}

	// Once it runs it may have read the library already: queue one behind it.
	if got, ok, err := s.ReceiveJobFrom(ctx, "index"); err != nil || !ok || got.ID != first.ID {
		t.Fatalf("ReceiveJobFrom = %+v, %v, %v", got, ok, err)
	}
	second, created, err := a.EnqueueJobUnlessQueued(ctx, "index.library", lib)
	if err != nil || !created || second.ID == first.ID {
		t.Fatalf("while one runs = %+v, %v, %v; want a new job behind it", second, created, err)
	}
	if again, created, err := a.EnqueueJobUnlessQueued(ctx, "index.library", lib); err != nil || created || again.ID != second.ID {
		t.Errorf("with one running and one waiting = %+v, %v, %v; want the waiting one", again, created, err)
	}
	// EnqueueJobOnce still counts the running one.
	if once, created, err := a.EnqueueJobOnce(ctx, "index.library", lib); err != nil || created || once.ID != first.ID {
		t.Errorf("EnqueueJobOnce = %+v, %v, %v; want the running one", once, created, err)
	}
	// A failed attempt waiting for its retry reads afresh, so it counts.
	if err := s.FinishJob(ctx, first.ID, ""); err != nil {
		t.Fatal(err)
	}
	for {
		got, ok, err := s.ReceiveJobFrom(ctx, "index")
		if err != nil || !ok {
			t.Fatalf("ReceiveJobFrom before the second job = %v, %v", ok, err)
		}
		if got.ID == second.ID {
			break
		}
	}
	if err := s.RetryJob(ctx, second.ID, "embed failed", time.Minute); err != nil {
		t.Fatal(err)
	}
	if again, created, err := a.EnqueueJobUnlessQueued(ctx, "index.library", lib); err != nil || created || again.ID != second.ID {
		t.Errorf("with one waiting for a retry = %+v, %v, %v; want that one", again, created, err)
	}
}

func TestEnqueueScheduledJobUnlessQueuedRecordsTheSchedule(t *testing.T) {
	t.Parallel()
	s, _ := openIdentity(t)
	ctx := context.Background()
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	lib := []byte("library-1")

	first, created, err := a.EnqueueScheduledJobUnlessQueued(ctx, "plex.sync_library", lib)
	if err != nil || !created || !first.Scheduled {
		t.Fatalf("first = %+v, %v, %v; want a scheduled job", first, created, err)
	}
	if again, created, err := a.EnqueueScheduledJobUnlessQueued(ctx, "plex.sync_library", lib); err != nil || created || again.ID != first.ID {
		t.Errorf("while one waits = %+v, %v, %v; want the waiting one", again, created, err)
	}
	if got, ok, err := s.ReceiveJobFrom(ctx, "plex"); err != nil || !ok || got.ID != first.ID {
		t.Fatalf("ReceiveJobFrom = %+v, %v, %v", got, ok, err)
	}
	second, created, err := a.EnqueueScheduledJobUnlessQueued(ctx, "plex.sync_library", lib)
	if err != nil || !created || second.ID == first.ID || !second.Scheduled {
		t.Errorf("while one runs = %+v, %v, %v; want a new scheduled job behind it", second, created, err)
	}
}

// A job queued before queues existed moves from the one old queue to its own.
func TestMigrationMovesWaitingJobsToTheirQueues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "mithrandir.db"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	p, err := newProvider(s.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 43); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO goqite (id, queue, body) VALUES ('m_sync', 'jobs', CAST('run-sync' AS BLOB)), ('m_apply', 'jobs', CAST('run-apply' AS BLOB)), ('m_stray', 'jobs', CAST('gone' AS BLOB))`,
		`INSERT INTO job_runs (id, type, status, message_id, payload, created_at, updated_at) VALUES
			('run-sync', 'plex.sync', 'queued', 'm_sync', x'', 1, 1), ('run-apply', 'output.apply', 'running', 'm_apply', x'', 2, 2),
			('run-done', 'chat.turn', 'queued', 'm_done', x'', 3, 3)`,
		`UPDATE job_runs SET status = 'succeeded', finished_at = 4 WHERE id = 'run-done'`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for id, queue := range map[string]string{"run-sync": "plex", "run-apply": "output", "run-done": "chat"} {
		if run, err := s.JobRunByID(ctx, id); err != nil || run.Queue != queue {
			t.Errorf("%s is on queue %q (%v), want %q", id, run.Queue, err, queue)
		}
	}
	if n, err := s.RecoverJobs(ctx); err != nil || n != 1 {
		t.Fatalf("RecoverJobs = %d, %v; want the apply", n, err)
	}
	for queue, id := range map[string]string{"plex": "run-sync", "output": "run-apply"} {
		if run, ok, err := s.ReceiveJobFrom(ctx, queue); err != nil || !ok || run.ID != id {
			t.Errorf("ReceiveJobFrom(%s) = %+v, %v, %v; want %s", queue, run, ok, err, id)
		}
	}
	// The message with no run stays where it was; nothing receives it.
	if queues, err := s.ReadyJobQueues(ctx); err != nil || !slices.Equal(queues, []string{"jobs"}) {
		t.Errorf("ReadyJobQueues = %v, %v; want only the old queue's stray message", queues, err)
	}
}
