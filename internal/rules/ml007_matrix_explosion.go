package rules

import (
	"sort"

	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

type matrixExplosionRule struct{ meta }

var matrixExplosion = &matrixExplosionRule{meta{
	id:       "ML007",
	name:     "matrix-explosion",
	severity: SeverityWarning,
	summary:  "matrix expands to more jobs than the limit on push/pull_request",
	why: "Every combination is a separate job, billed separately and rounded up to a whole " +
		"minute. A large matrix on every push or PR update multiplies the cost of each commit.",
}}

// Above this many base combinations we don't enumerate; it's over any sane limit.
const matrixEnumerateCap = 4096

type combo map[string]actionlint.RawYAMLValue

// matchesAll reports whether every assignment in a is present in c.
func (c combo) matchesAll(a map[string]*actionlint.MatrixAssign) bool {
	for k, as := range a {
		v, ok := c[k]
		if !ok || as == nil || !v.Equals(as.Value) {
			return false
		}
	}
	return true
}

// matrixSize returns how many jobs a matrix expands to, following GitHub's
// rules for include and exclude. ok is false when that can't be known
// statically (the matrix or part of it comes from an expression).
func matrixSize(m *actionlint.Matrix) (n int, ok bool) {
	if m == nil || m.Expression != nil {
		return 0, false
	}
	names := make([]string, 0, len(m.Rows))
	total := 1
	for name, row := range m.Rows {
		if row == nil || row.Expression != nil {
			return 0, false
		}
		names = append(names, name)
		total *= len(row.Values)
		if total > matrixEnumerateCap {
			return total, true
		}
	}
	sort.Strings(names)

	var base []combo
	if len(names) > 0 && total > 0 {
		base = []combo{{}}
		for _, name := range names {
			var next []combo
			for _, c := range base {
				for _, v := range m.Rows[name].Values {
					nc := combo{name: v}
					for k, cv := range c {
						nc[k] = cv
					}
					next = append(next, nc)
				}
			}
			base = next
		}
	}

	if m.Exclude != nil {
		if m.Exclude.Expression != nil {
			return 0, false
		}
		kept := base[:0]
		for _, c := range base {
			excluded := false
			for _, ex := range m.Exclude.Combinations {
				if ex == nil || ex.Expression != nil {
					return 0, false
				}
				if c.matchesAll(ex.Assigns) {
					excluded = true
					break
				}
			}
			if !excluded {
				kept = append(kept, c)
			}
		}
		base = kept
	}

	extra := 0
	if m.Include != nil {
		if m.Include.Expression != nil {
			return 0, false
		}
		for _, inc := range m.Include.Combinations {
			if inc == nil || inc.Expression != nil {
				return 0, false
			}
			// An include joins every combination whose original values it
			// doesn't overwrite. If it fits none, it's a new job.
			fits := false
			for _, c := range base {
				fitsThis := true
				for k, as := range inc.Assigns {
					if _, orig := m.Rows[k]; orig && (as == nil || !c[k].Equals(as.Value)) {
						fitsThis = false
						break
					}
				}
				if fitsThis {
					fits = true
					break
				}
			}
			if !fits {
				extra++
			}
		}
	}
	return len(base) + extra, true
}

// offPushAndPR reports whether a job's if: keeps it from running on pushes
// and pull requests.
func offPushAndPR(w *actionlint.Workflow, cond *actionlint.String) bool {
	if cond == nil {
		return false
	}
	c := cond.Value
	return c == "false" || c == "${{ false }}" ||
		onlyOn(c, "schedule", "workflow_dispatch", "release", "workflow_run", "issue_comment") ||
		(neverOn(c, "push") && neverOn(c, "pull_request") &&
			(webhook(w, "pull_request_target") == nil || neverOn(c, "pull_request_target")))
}

func (r *matrixExplosionRule) Check(f *load.File, s Settings) []Finding {
	if webhook(f.Workflow, "push", "pull_request", "pull_request_target") == nil {
		return nil
	}
	var out []Finding
	for _, j := range jobs(f.Workflow) {
		if j.Strategy == nil || j.Strategy.Matrix == nil || offPushAndPR(f.Workflow, j.If) {
			continue
		}
		n, ok := matrixSize(j.Strategy.Matrix)
		if !ok || n <= s.MatrixMaxJobs {
			continue
		}
		out = append(out, r.at(f, j.Strategy.Matrix.Pos,
			"matrix in job %q expands to %d jobs (limit %d), and they all run on every push or PR update",
			j.ID.Value, n, s.MatrixMaxJobs))
	}
	return out
}
