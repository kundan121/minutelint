package rules

import (
	"regexp"
	"strings"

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

// A group that is the branch name for both events makes one run cancel the other.
var branchGroup = regexp.MustCompile(`(github\.head_ref|pull_request\.head\.ref)\s*\|\|\s*github\.ref_name`)

func sharesBranchGroup(c *actionlint.Concurrency) bool {
	// With the event name in the group, the two runs land in different groups.
	return cancels(c) && c.Group != nil && branchGroup.MatchString(c.Group.Value) &&
		!strings.Contains(c.Group.Value, "github.event_name")
}

// Conditions that are only true for a pull request from a fork.
var forksOnly = regexp.MustCompile(`pull_request\.head\.repo\.(full_name|owner\.login|id)\s*!=` +
	`|!=\s*github\.event\.pull_request\.head\.repo\.` +
	`|(^|[^!\w.])github\.event\.pull_request\.head\.repo\.fork(\s*==\s*true)?\s*($|\)|\||&|\})`)

// runsOnce reports whether an if: keeps a job from running for both the push
// and the pull request of one commit. pr is the pull request trigger's name.
func runsOnce(cond, pr string) bool {
	cond = spaceAfterNot.ReplaceAllString(cond, "!")
	if negatesTrigger(cond) {
		return false
	}
	// The usual guard: push covers branches in this repo, pull_request forks.
	return forksOnly.MatchString(cond) ||
		onlyOn(cond, "push") || onlyOn(cond, "pull_request", "pull_request_target") ||
		neverOn(cond, "push") || neverOn(cond, pr)
}

func (r *duplicateTriggersRule) Check(f *load.File, _ Settings) []Finding {
	w := f.Workflow
	push := webhook(w, "push")
	// Only a pull_request trigger that fires on new commits doubles them up.
	pr := supersedable(w)
	if push == nil || pr == nil || !pushRunsOnAllBranches(push) {
		return nil
	}
	if sharesBranchGroup(w.Concurrency) || everyJob(w, func(cond string) bool { return runsOnce(cond, pr.Hook.Value) }) {
		return nil
	}
	return []Finding{r.at(f, push.Hook.Pos,
		"push runs on every branch and %s is also set, so commits on PR branches run twice; limit push to your default branch",
		pr.Hook.Value)}
}
