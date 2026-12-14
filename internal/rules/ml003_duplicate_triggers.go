package rules

import (
	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

type duplicateTriggersRule struct{ meta }

var duplicateTriggers = &duplicateTriggersRule{meta{
	id:       "ML003",
	name:     "duplicate-triggers",
	severity: SeverityWarning,
	summary:  "push on all branches plus pull_request runs PR commits twice",
	why: "When push isn't limited to some branches, a commit pushed to a PR branch triggers " +
		"both a push run and a pull_request run of the same code.",
}}

// pushRunsOnAllBranches reports whether a push trigger fires for (nearly)
// every branch.
func pushRunsOnAllBranches(p *actionlint.WebhookEvent) bool {
	if p.Branches != nil {
		for _, v := range p.Branches.Values {
			if v.Value == "**" || v.Value == "*" {
				return true
			}
		}
		return false
	}
	if p.BranchesIgnore != nil {
		// Everything except a few branches still includes PR branches.
		return true
	}
	// With only tags/tags-ignore, push doesn't run for branches at all.
	return p.Tags == nil && p.TagsIgnore == nil
}

func (r *duplicateTriggersRule) Check(f *load.File, _ Settings) []Finding {
	w := f.Workflow
	push := webhook(w, "push")
	pr := webhook(w, "pull_request", "pull_request_target")
	if push == nil || pr == nil || !pushRunsOnAllBranches(push) {
		return nil
	}
	return []Finding{r.at(f, push.Hook.Pos,
		"push runs on every branch and %s is also set, so commits on PR branches run twice; limit push to your default branch",
		pr.Hook.Value)}
}
