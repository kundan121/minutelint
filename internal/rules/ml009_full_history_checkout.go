package rules

import (
	"strings"

	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

type fullHistoryCheckoutRule struct{ meta }

var fullHistoryCheckout = &fullHistoryCheckoutRule{meta{
	id:       "ML009",
	name:     "full-history-checkout",
	severity: SeverityInfo,
	summary:  "checkout with fetch-depth: 0 and nothing that needs the history",
	why: "fetch-depth: 0 clones every commit, branch and tag. On a big or old repo that's " +
		"slow on every run, and most jobs only need the latest commit.",
}}

// Commands and tools in run: scripts that need git history or tags.
var historyCommands = []string{
	"git describe", "git log", "git rev-list", "git merge-base", "git blame", "git shortlog",
	"git diff origin", "git diff --name-only", "git diff ${{", "git tag", "changelog", "semantic-release", "goreleaser", "git-cliff",
	"release-please", "standard-version", "lerna", "nx affected", "setuptools_scm",
	"setuptools-scm", "versioneer", "gitversion", "commitlint", "gitleaks", "trufflehog",
	"sonar", "nbgv", "minver", "dunamai", "hatch-vcs", "poetry-dynamic-versioning", "git-chglog",
}

// Substrings in uses: that point at an action needing history.
var historyActions = []string{
	"goreleaser", "release", "changelog", "gitversion", "sonar", "semantic", "commitlint",
	"gitleaks", "trufflehog", "changed-files", "paths-filter", "nx-set-shas", "version",
	"tag", "git-cliff",
}

// Words in a job ID or name that say the job is about releasing.
var historyJobWords = []string{"release", "changelog", "version", "tag", "publish", "sonar"}

func needsHistory(j *actionlint.Job) bool {
	name := strings.ToLower(j.ID.Value)
	if j.Name != nil {
		name += " " + strings.ToLower(j.Name.Value)
	}
	for _, w := range historyJobWords {
		if strings.Contains(name, w) {
			return true
		}
	}
	for _, s := range j.Steps {
		switch e := s.Exec.(type) {
		case *actionlint.ExecRun:
			if e.Run == nil {
				continue
			}
			run := strings.ToLower(e.Run.Value)
			for _, c := range historyCommands {
				if strings.Contains(run, c) {
					return true
				}
			}
		case *actionlint.ExecAction:
			if e.Uses == nil || strings.HasPrefix(strings.ToLower(e.Uses.Value), "actions/checkout@") {
				continue
			}
			uses := strings.ToLower(e.Uses.Value)
			for _, a := range historyActions {
				if strings.Contains(uses, a) {
					return true
				}
			}
		}
	}
	return false
}

func (r *fullHistoryCheckoutRule) Check(f *load.File, _ Settings) []Finding {
	var out []Finding
	for _, j := range jobs(f.Workflow) {
		if f.HasParallelSteps(j.ID.Value) {
			continue
		}
		for _, a := range actionSteps(j) {
			if !strings.HasPrefix(strings.ToLower(a.Uses.Value), "actions/checkout@") {
				continue
			}
			if v, ok := inputValue(a, "fetch-depth"); !ok || v != "0" {
				continue
			}
			if needsHistory(j) {
				break
			}
			out = append(out, r.at(f, a.Inputs["fetch-depth"].Value.Pos,
				"job %q checks out the full history (fetch-depth: 0) but nothing in it looks like it needs tags or old commits",
				j.ID.Value))
		}
	}
	return out
}
