package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

type modelUsageInput struct {
	Since time.Time `query:"since" doc:"Start of the period, inclusive (RFC 3339). Defaults with until to the current calendar month in UTC."`
	Until time.Time `query:"until" doc:"End of the period, exclusive (RFC 3339)"`
}

type providerUsage struct {
	ProviderID      string `json:"providerId"`
	ProviderName    string `json:"providerName"`
	MonthlyTokenCap int64  `json:"monthlyTokenCap" doc:"0 means no cap"`
	Calls           int64  `json:"calls"`
	FailedCalls     int64  `json:"failedCalls"`
	InputTokens     int64  `json:"inputTokens" doc:"Every input token, including those read from or written to the prompt cache"`
	OutputTokens    int64  `json:"outputTokens"`
	CacheRead       int64  `json:"cacheReadTokens" doc:"Input tokens read from the host's prompt cache"`
	CacheWrite      int64  `json:"cacheWriteTokens" doc:"Input tokens written to the host's prompt cache"`
	LatencyMs       int64  `json:"latencyMs" doc:"Total time spent in calls"`
}

type modelUsageOutput struct {
	Body struct {
		Since     time.Time       `json:"since"`
		Until     time.Time       `json:"until"`
		Providers []providerUsage `json:"providers" doc:"Every configured provider, by name, with zeros when it made no calls"`
	}
}

func registerModelUsage(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getModelUsage", Method: http.MethodGet, Path: "/api/v1/admin/model-usage",
		Summary:     "Tokens and latency per model provider",
		Description: "Sums every model call per provider over a period: provider tests, chat, categorization and embeddings.",
		Tags:        []string{"admin"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity},
	}, d.getModelUsage)
}

// getModelUsage serves GET /api/v1/admin/model-usage.
func (d Deps) getModelUsage(ctx context.Context, in *modelUsageInput) (*modelUsageOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	since, until := in.Since, in.Until
	if since.IsZero() && until.IsZero() {
		t := d.Clock().UTC()
		since = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
		until = since.AddDate(0, 1, 0)
	}
	if since.IsZero() || until.IsZero() || !since.Before(until) {
		return nil, huma.Error422UnprocessableEntity("give both since and until, with since before until, or neither")
	}
	rows, err := a.AIUsageByProvider(ctx, since, until)
	if err != nil {
		return nil, internalError(ctx, d, "model usage", err)
	}
	out := &modelUsageOutput{}
	out.Body.Since, out.Body.Until = since.UTC(), until.UTC()
	out.Body.Providers = make([]providerUsage, 0, len(rows))
	for _, r := range rows {
		out.Body.Providers = append(out.Body.Providers, providerUsage{
			ProviderID: r.ProviderID, ProviderName: r.ProviderName, MonthlyTokenCap: r.MonthlyTokenCap,
			Calls: r.Calls, FailedCalls: r.FailedCalls, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens,
			CacheRead: r.CacheReadTokens, CacheWrite: r.CacheWriteTokens,
			LatencyMs: r.Latency.Milliseconds(),
		})
	}
	return out, nil
}
