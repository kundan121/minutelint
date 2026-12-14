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

func (r *noConcurrencyCancelRule) Check(f *load.File) []Finding {
	w := f.Workflow
	pr := webhook(w, "pull_request", "pull_request_target")
	if pr == nil {
		return nil
	}
	if cancels(w.Concurrency) {
		return nil
	}

	// Concurrency set on every job is fine too.
	js := jobs(w)
	allJobs := len(js) > 0
	for _, j := range js {
		if !cancels(j.Concurrency) {
			allJobs = false
			break
		}
	}
	if allJobs {
		return nil
	}

	if w.Concurrency != nil {
		return []Finding{r.at(f, w.Concurrency.Pos,
			"concurrency is set but cancel-in-progress is not true, so superseded PR runs keep running")}
	}
	return []Finding{r.at(f, pr.Hook.Pos,
		"workflow runs on %s but has no concurrency group with cancel-in-progress: true", pr.Hook.Value)}
}
