package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type libraryIDInput struct {
	ID string `path:"id" maxLength:"64"`
}

type categorizeStatusOutput struct {
	Body struct {
		Available    bool                `json:"available" doc:"Whether the user can run a categorization now"`
		Unavailable  string              `json:"unavailable,omitempty" doc:"Why not, when available is false"`
		Job          *events.Job         `json:"job,omitempty" doc:"The queued or running categorization, absent when there is none"`
		Judged       int64               `json:"judged" doc:"Groups judged so far by the running job, or by a failed run that the next run continues"`
		Kept         int64               `json:"kept" doc:"Of those, the groups kept as proposals"`
		JudgedBefore int                 `json:"judgedBefore" doc:"Groups that earlier runs judged and remember"`
		Remaining    int                 `json:"remaining" doc:"Groups no run has judged yet, or that gained an item since: what the next runs judge, one batch each"`
		Estimate     *categorizeEstimate `json:"estimate,omitempty" doc:"A rough size of the next run, absent when none can run or nothing remains"`
		LastRun      *categorizeLastRun  `json:"lastRun,omitempty" doc:"The latest finished run and the tokens ai_usage recorded for its calls"`
		Stale        bool                `json:"stale" doc:"The library changed since its groups were last counted: judgedBefore, remaining and estimate are from before, and a recount (a summary.categorize job) is queued"`
	}
}

type categorizeEstimate struct {
	Groups     int      `json:"groups" doc:"Groups the next run judges, one call each"`
	TokensLow  int      `json:"tokensLow" doc:"Tokens in and out if every group is answered at once"`
	TokensHigh int      `json:"tokensHigh" doc:"Tokens in and out if every group needs its one retry"`
	CostLow    *float64 `json:"costLow,omitempty" doc:"US dollars at tokensLow, absent when the model's price is unknown, as for a local model"`
	CostHigh   *float64 `json:"costHigh,omitempty" doc:"US dollars at tokensHigh"`
}

type categorizeLastRun struct {
	JobID        string    `json:"jobId"`
	Status       string    `json:"status" enum:"succeeded,failed"`
	FinishedAt   time.Time `json:"finishedAt"`
	Calls        int64     `json:"calls" doc:"Model calls recorded while the run ran"`
	InputTokens  int64     `json:"inputTokens" doc:"Every input token, including those read from or written to the prompt cache"`
	OutputTokens int64     `json:"outputTokens"`
	CacheRead    int64     `json:"cacheReadTokens" doc:"Input tokens read from the host's prompt cache"`
	CacheWrite   int64     `json:"cacheWriteTokens" doc:"Input tokens written to the host's prompt cache"`
}

type categorizeOutput struct {
	Body struct {
		Job     events.Job `json:"job"`
		Started bool       `json:"started" doc:"False when a categorization of this library was already queued or running"`
	}
}

// registerCategorize adds auto-categorization of a library: its status and
// the Run button. Running only queues the proposals.categorize job, which
// stages proposals and never writes to Plex.
func registerCategorize(api huma.API, d Deps) {
	tags := []string{"proposals"}
	huma.Register(api, huma.Operation{
		OperationID: "getLibraryCategorization",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries/{id}/categorize",
		Summary:     "Whether the user can auto-categorize a library, and the progress of a run",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, func(ctx context.Context, in *libraryIDInput) (*categorizeStatusOutput, error) {
		p, _, err := libraryAccess(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		st, err := d.Categorize.Status(ctx, p.Tenant, in.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, huma.Error404NotFound("no such library")
		}
		if err != nil {
			d.Logger.ErrorContext(ctx, "categorize status", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		out := &categorizeStatusOutput{}
		out.Body.Available, out.Body.Judged, out.Body.Kept = st.Unavailable == nil, st.Judged, st.Kept
		out.Body.JudgedBefore, out.Body.Remaining, out.Body.Stale = st.JudgedBefore, st.Remaining, st.Stale
		if st.Unavailable != nil {
			out.Body.Unavailable = reason(st.Unavailable)
		}
		if st.Active != nil {
			job := jobJSON(*st.Active)
			out.Body.Job = &job
		}
		if n := st.Next; n != nil && n.Groups > 0 {
			e := &categorizeEstimate{Groups: n.Groups, TokensLow: n.InputLow + n.OutputLow, TokensHigh: n.InputHigh + n.OutputHigh}
			if low, high, ok := n.Cost(); ok {
				e.CostLow, e.CostHigh = &low, &high
			}
			out.Body.Estimate = e
		}
		if l := st.Last; l != nil {
			out.Body.LastRun = &categorizeLastRun{
				JobID: l.JobID, Status: string(l.Status), FinishedAt: l.FinishedAt,
				Calls: l.Calls, InputTokens: l.InputTokens, OutputTokens: l.OutputTokens,
				CacheRead: l.CacheReadTokens, CacheWrite: l.CacheWriteTokens,
			}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "categorizeLibrary",
		Method:        http.MethodPost,
		Path:          "/api/v1/libraries/{id}/categorize",
		Summary:       "Queue an auto-categorization of a library; it stages proposals for review",
		Tags:          tags,
		DefaultStatus: http.StatusAccepted,
		Errors:        []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusBadGateway},
	}, func(ctx context.Context, in *libraryIDInput) (*categorizeOutput, error) {
		p, _, err := libraryAccess(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		run, started, err := d.Categorize.Start(ctx, p.Tenant, in.ID)
		switch {
		case errors.Is(err, categorize.ErrServerOwnerRequired), errors.Is(err, categorize.ErrNoModel), errors.Is(err, categorize.ErrLibraryDisabled):
			return nil, huma.Error409Conflict(reason(err))
		case errors.Is(err, store.ErrNotFound):
			return nil, huma.Error404NotFound("no such library")
		case err != nil:
			d.Logger.ErrorContext(ctx, "start categorize", "err", err)
			return nil, huma.Error500InternalServerError("")
		}
		out := &categorizeOutput{}
		out.Body.Job, out.Body.Started = jobJSON(run), started
		return out, nil
	})
}

// reason is an error's message for people, without a machine-readable code
// prefix such as "server_owner_required: ".
func reason(err error) string {
	msg := err.Error()
	if code, rest, ok := strings.Cut(msg, ": "); ok && !strings.Contains(code, " ") {
		return rest
	}
	return msg
}
