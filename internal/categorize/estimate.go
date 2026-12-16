package categorize

import (
	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
)

// Estimate is a rough size of a run before it starts: its calls' tokens
// in and out, without and with one retry per group, and their cost when the
// model's price is known.
type Estimate struct {
	Groups                int
	InputLow, InputHigh   int
	OutputLow, OutputHigh int
	// Price is nil when no price is known, as for a local model.
	Price *ai.Price
}

// Cost is the estimate's cost range in US dollars; ok is false when the
// price is unknown.
func (e Estimate) Cost() (low, high float64, ok bool) {
	if e.Price == nil {
		return 0, 0, false
	}
	return e.Price.Cost(e.InputLow, e.OutputLow), e.Price.Cost(e.InputHigh, e.OutputHigh), true
}

// The expected answer: the schema's keys, a title, a reason and the members,
// about two tokens each. The budget's reserve bounds it.
const (
	replyTokens    = 80
	replyPerMember = 2
)

// estimate sizes the calls judge makes for groups on a model with window
// tokens: each group's prompt, built and fitted as judge builds it, plus its
// expected answer. The high end retries every group once, with room for the
// validation error. A group that does not fit is skipped without a call.
func estimate(p prompts, groups []candidates.Group, byID map[string]candidates.Item, window int) Estimate {
	var e Estimate
	for _, g := range groups {
		items := make([]candidates.Item, 0, len(g.Items))
		for _, id := range g.Items {
			items = append(items, byID[id])
		}
		budget := candidates.NewBudget(window, candidates.EstimateTokens(p.systemFor(g)+"\n"+p.ask(g))+answerTokens)
		fit, ok := candidates.Fit(items, candidates.TierFor(budget.Window), budget.Items)
		if !ok {
			continue
		}
		in := budget.Fixed + fit.Tokens
		out := min(budget.Reserve, replyTokens+replyPerMember*len(fit.Items))
		e.Groups++
		e.InputLow += in
		e.OutputLow += out
		e.InputHigh += 2*in + budget.Retry
		e.OutputHigh += 2 * out
	}
	return e
}
