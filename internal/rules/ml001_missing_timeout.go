package rules

import "github.com/kundan121/minutelint/internal/load"

type missingTimeoutRule struct{ meta }

var missingTimeout = &missingTimeoutRule{meta{
	id:       "ML001",
	name:     "missing-timeout",
	severity: SeverityWarning,
	summary:  "job has no timeout-minutes, so the 360-minute default applies",
	why: "A job without timeout-minutes can run for 6 hours before GitHub kills it. " +
		"A hung test or a stuck network call bills the whole time.",
}}

func (r *missingTimeoutRule) Check(f *load.File, _ Settings) []Finding {
	var out []Finding
	for _, j := range jobs(f.Workflow) {
		// Jobs that call a reusable workflow can't set timeout-minutes;
		// the called workflow's jobs are checked in their own file.
		if j.WorkflowCall != nil || j.TimeoutMinutes != nil {
			continue
		}
		fd := r.at(f, j.ID.Pos,
			"job %q has no timeout-minutes, so a stuck run can bill up to 360 minutes", j.ID.Value)
		fd.FixAvailable = true // minutelint fix
		out = append(out, fd)
	}
	return out
}
