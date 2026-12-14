package store

import (
	"context"
	"fmt"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// AIUsage is one model call: who served it, for which role, the tokens it
// used and how long it took. OK is false for a call that failed.
// InputTokens includes the cache reads and writes, which are also counted
// apart.
type AIUsage struct {
	ProviderID       string
	Role             string
	Model            string
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	Latency          time.Duration
	OK               bool
	// Failure is why a failed call failed, such as "timeout" ("" when OK).
	Failure string
	// ToolCalls is how many tools the reply asked to call.
	ToolCalls int
}

// AITokenBudget is a provider's monthly cap and what it used since a time.
type AITokenBudget struct {
	Cap  int64
	Used int64
}

// AIProviderUsage sums a provider's calls over a period.
type AIProviderUsage struct {
	ProviderID      string
	ProviderName    string
	MonthlyTokenCap int64
	Calls           int64
	FailedCalls     int64
	InputTokens     int64
	OutputTokens    int64
	// CacheReadTokens and CacheWriteTokens are the part of InputTokens read
	// from and written to the host's prompt cache.
	CacheReadTokens  int64
	CacheWriteTokens int64
	Latency          time.Duration
}

type jobRunKey struct{}

// WithJobRun returns a context for the work of the job run with this id.
// The job runner calls every handler with one, so that a model call made
// anywhere under a job is recorded as that run's. An empty id is no run.
func WithJobRun(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, jobRunKey{}, id)
}

// JobRunID returns the id of the job run ctx works for, or "" outside a job.
func JobRunID(ctx context.Context) string {
	id, _ := ctx.Value(jobRunKey{}).(string)
	return id
}

// RecordAIUsage stores one model call at the store's current time, as made
// by the job run of ctx (WithJobRun) or, outside a job, by none. Model calls
// run with no signed-in user, so this is instance-level.
func (s *Store) RecordAIUsage(ctx context.Context, u AIUsage) error {
	err := s.q.RecordAIUsage(ctx, db.RecordAIUsageParams{
		ProviderID: u.ProviderID, Role: u.Role, Model: u.Model,
		InputTokens: int64(u.InputTokens), OutputTokens: int64(u.OutputTokens),
		CacheReadTokens: int64(u.CacheReadTokens), CacheWriteTokens: int64(u.CacheWriteTokens),
		LatencyMs: u.Latency.Milliseconds(), Ok: boolInt(u.OK), Failure: u.Failure, ToolCalls: int64(u.ToolCalls),
		CreatedAt: s.nowMillis(),
		JobRunID:  nullString(JobRunID(ctx)),
	})
	if err != nil {
		return fmt.Errorf("record ai usage: %w", err)
	}
	return nil
}

// AITokenBudget returns the provider's cap and the tokens it used since
// since. An unknown provider is ErrNotFound.
func (s *Store) AITokenBudget(ctx context.Context, providerID string, since time.Time) (AITokenBudget, error) {
	r, err := s.q.AIProviderTokenBudget(ctx, db.AIProviderTokenBudgetParams{ProviderID: providerID, Since: since.UnixMilli()})
	if err != nil {
		return AITokenBudget{}, notFound("ai provider", err)
	}
	return AITokenBudget{Cap: r.MonthlyTokenCap, Used: r.UsedTokens}, nil
}

// AIRoleProvider returns the provider and model picked for role, for the
// jobs that call it. A role with no model picked is ErrNotFound.
func (s *Store) AIRoleProvider(ctx context.Context, role string) (AIProvider, string, error) {
	r, err := s.q.AIRoleProvider(ctx, role)
	if err != nil {
		return AIProvider{}, "", notFound("ai role model", err)
	}
	return aiProviderFromRow(r.AiProvider), r.Model, nil
}

// AIUsageByProvider sums usage per provider for calls in [since, until),
// with every provider listed, by name.
func (a *Admin) AIUsageByProvider(ctx context.Context, since, until time.Time) ([]AIProviderUsage, error) {
	rows, err := a.t.s.q.AdminAIUsageByProvider(ctx, db.AdminAIUsageByProviderParams{
		Since: since.UnixMilli(), Until: until.UnixMilli(), AdminID: a.t.userID,
	})
	if err != nil {
		return nil, fmt.Errorf("ai usage by provider: %w", err)
	}
	out := make([]AIProviderUsage, 0, len(rows))
	for _, r := range rows {
		out = append(out, AIProviderUsage{
			ProviderID: r.ProviderID, ProviderName: r.ProviderName, MonthlyTokenCap: r.MonthlyTokenCap,
			Calls: r.Calls, FailedCalls: r.FailedCalls, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens,
			CacheReadTokens: r.CacheReadTokens, CacheWriteTokens: r.CacheWriteTokens,
			Latency: time.Duration(r.LatencyMs) * time.Millisecond,
		})
	}
	return out, nil
}

// JobRunAIUsage is a finished job and the model calls it made.
type JobRunAIUsage struct {
	JobID        string
	Status       JobStatus
	FinishedAt   time.Time
	Calls        int64
	InputTokens  int64
	OutputTokens int64
	// CacheReadTokens and CacheWriteTokens are the part of InputTokens read
	// from and written to the host's prompt cache.
	CacheReadTokens, CacheWriteTokens int64
}

// LastJobRunAIUsage returns this user's latest finished job of jobType with
// payload, with the tokens of the role's calls its last attempt made. Jobs
// of other queues that ran meanwhile are not counted, whatever they called.
// With no finished job it is ErrNotFound.
func (t *Tenant) LastJobRunAIUsage(ctx context.Context, jobType string, payload []byte, role string) (JobRunAIUsage, error) {
	r, err := t.s.q.TenantLastJobRunAIUsage(ctx, db.TenantLastJobRunAIUsageParams{
		Role: role, UserID: nullString(t.userID), Type: jobType, Payload: nonNil(payload),
	})
	if err != nil {
		return JobRunAIUsage{}, notFound("finished job run", err)
	}
	return JobRunAIUsage{
		JobID: r.ID, Status: JobStatus(r.Status), FinishedAt: fromMillis(r.FinishedAt.Int64),
		Calls: r.Calls, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens,
		CacheReadTokens: r.CacheReadTokens, CacheWriteTokens: r.CacheWriteTokens,
	}, nil
}
