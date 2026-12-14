package rules

import (
	"strings"

	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

type timeoutTooHighRule struct{ meta }

var timeoutTooHigh = &timeoutTooHighRule{meta{
	id:       "ML010",
	name:     "timeout-too-high",
	severity: SeverityInfo,
	summary:  "timeout-minutes above the limit on a GitHub-hosted runner",
	why: "A timeout is only as useful as it is tight. If a job normally takes 10 minutes, " +
		"timeout-minutes: 300 still lets a hung run bill for 5 hours.",
}}

// githubHosted reports whether a job runs on a GitHub-hosted runner, as far
// as we can tell. Runner groups usually mean self-hosted or larger runners.
func githubHosted(r *actionlint.Runner) bool {
	if r == nil || r.Group != nil {
		return false
	}
	for _, l := range r.Labels {
		if strings.EqualFold(l.Value, "self-hosted") {
			return false
		}
	}
	return true
}

func (r *timeoutTooHighRule) Check(f *load.File, s Settings) []Finding {
	var out []Finding
	for _, j := range jobs(f.Workflow) {
		t := j.TimeoutMinutes
		if t == nil || t.Expression != nil || t.Value <= float64(s.MaxTimeoutMinutes) || !githubHosted(j.RunsOn) {
			continue
		}
		out = append(out, r.at(f, t.Pos,
			"job %q has timeout-minutes: %g, more than %d; a stuck run on a GitHub-hosted runner bills all of it",
			j.ID.Value, t.Value, s.MaxTimeoutMinutes))
	}
	return out
}
