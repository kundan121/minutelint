package rules

import (
	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

type noConcurrencyCancelRule struct{ meta }

var noConcurrencyCancel = &noConcurrencyCancelRule{meta{
	id:       "ML002",
	name:     "no-concurrency-cancel",
	severity: SeverityWarning,
	summary:  "pull_request workflow doesn't cancel superseded runs",
	why: "Without a concurrency group that has cancel-in-progress: true, every push to a PR " +
		"starts a new run while the old one keeps going and keeps billing.",
}}

// cancels reports whether a concurrency block cancels in-progress runs.
// An expression counts: the common pattern is
// cancel-in-progress: ${{ github.event_name == 'pull_request' }}.
func cancels(c *actionlint.Concurrency) bool {
	if c == nil || c.CancelInProgress == nil {
		return false
	}
	return c.CancelInProgress.Value || c.CancelInProgress.Expression != nil
}

// declines reports whether a block says cancel-in-progress: false outright.
// Someone chose that, often for deploys or jobs that write state.
func declines(c *actionlint.Concurrency) bool {
	return c != nil && c.CancelInProgress != nil && c.CancelInProgress.Expression == nil && !c.CancelInProgress.Value
}

// supersedable returns the first pull_request or pull_request_target trigger
// that fires on new pushes to the PR branch (the synchronize activity type).
// With no types: the default set includes synchronize. A workflow that only
// runs on, say, closed or labeled runs once per event, so there's nothing to
// cancel.
func supersedable(w *actionlint.Workflow) *actionlint.WebhookEvent {
	for _, e := range w.On {
		h, ok := e.(*actionlint.WebhookEvent)
		if !ok || h.Hook == nil {
			continue
		}
		if h.Hook.Value != "pull_request" && h.Hook.Value != "pull_request_target" {
			continue
		}
		if len(h.Types) == 0 {
			return h
		}
		for _, t := range h.Types {
			if t != nil && t.Value == "synchronize" {
				return h
			}
		}
	}
	return nil
}

func (r *noConcurrencyCancelRule) Check(f *load.File, _ Settings) []Finding {
	w := f.Workflow
	pr := supersedable(w)
	if pr == nil {
		return nil
	}
	// queue: max means every run is wanted, and GitHub rejects it together
	// with cancel-in-progress: true.
	if cancels(w.Concurrency) || declines(w.Concurrency) || f.QueuesRuns("") {
		return nil
	}

	// Concurrency set on every job is fine too. A job that calls a reusable
	// workflow counts, because the called workflow can cancel its own runs.
	js := jobs(w)
	allJobs := len(js) > 0
	for _, j := range js {
		if j.WorkflowCall == nil && !cancels(j.Concurrency) && !declines(j.Concurrency) && !f.QueuesRuns(j.ID.Value) {
			allJobs = false
			break
		}
	}
	if allJobs {
		return nil
	}

	if w.Concurrency != nil {
		fd := r.at(f, w.Concurrency.Pos,
			"concurrency is set but cancel-in-progress is not true, so superseded PR runs keep running")
		fd.FixAvailable = true
		return []Finding{fd}
	}
	fd := r.at(f, pr.Hook.Pos,
		"workflow runs on %s but has no concurrency group with cancel-in-progress: true", pr.Hook.Value)
	fd.FixAvailable = true
	return []Finding{fd}
}
