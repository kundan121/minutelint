package rules

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

type noDependencyCacheRule struct{ meta }

var noDependencyCache = &noDependencyCacheRule{meta{
	id:       "ML004",
	name:     "no-dependency-cache",
	severity: SeverityInfo,
	summary:  "setup-node/python/go/java without a dependency cache",
	why: "Without a cache, every run downloads and installs all dependencies again. " +
		"The setup actions can cache them with one input.",
}}

var (
	majorRe       = regexp.MustCompile(`^v?(\d+)`)
	shaRe         = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	commentVerRe  = regexp.MustCompile(`#\s*v?(\d+)`)
	cacheActionRe = regexp.MustCompile(`^actions/cache(/restore)?@`)
)

// actionRef splits "owner/repo@ref" and works out the major version. For
// SHA pins it reads a trailing "# v4.2.0" comment. 0 means unknown.
func actionRef(f *load.File, a *actionlint.ExecAction) (repo string, major int) {
	uses := a.Uses.Value
	at := strings.LastIndex(uses, "@")
	if at < 0 {
		return strings.ToLower(uses), 0
	}
	repo, ref := strings.ToLower(uses[:at]), uses[at+1:]
	var m []string
	if shaRe.MatchString(ref) {
		m = commentVerRe.FindStringSubmatch(f.Line(a.Uses.Pos.Line))
	} else {
		m = majorRe.FindStringSubmatch(ref)
	}
	if m != nil {
		major, _ = strconv.Atoi(m[1])
	}
	return repo, major
}

func hasCacheStep(j *actionlint.Job) bool {
	for _, a := range actionSteps(j) {
		if cacheActionRe.MatchString(strings.ToLower(a.Uses.Value)) {
			return true
		}
	}
	return false
}

// missingCache returns a message if a setup action is not caching, or "".
func missingCache(f *load.File, a *actionlint.ExecAction) string {
	repo, major := actionRef(f, a)
	cache, cacheSet := inputValue(a, "cache")
	enabled := cacheSet && cache != "" && cache != "false"
	switch repo {
	case "actions/setup-python", "actions/setup-java":
		if !enabled {
			return repo + ` has no "cache:" input`
		}
	case "actions/setup-node":
		if enabled {
			return ""
		}
		// v5+ caches npm automatically when package.json names npm as its
		// package manager. We can't see that from here, so only flag v5+
		// when caching is switched off explicitly. Unknown versions are
		// treated as current.
		if major >= 1 && major <= 4 {
			return repo + `@v` + strconv.Itoa(major) + ` has no "cache:" input`
		}
		if pmc, ok := inputValue(a, "package-manager-cache"); ok && pmc == "false" {
			return repo + ` has package-manager-cache: false and no "cache:" input`
		}
	case "actions/setup-go":
		// Caching is on by default since v4.
		if major >= 1 && major <= 3 {
			if cache != "true" {
				return repo + `@v` + strconv.Itoa(major) + ` doesn't cache by default and has no "cache: true"`
			}
			return ""
		}
		if cacheSet && cache == "false" {
			return repo + ` has cache: false`
		}
	}
	return ""
}

func (r *noDependencyCacheRule) Check(f *load.File, _ Settings) []Finding {
	var out []Finding
	for _, j := range jobs(f.Workflow) {
		if hasCacheStep(j) || f.HasParallelSteps(j.ID.Value) {
			continue
		}
		for _, a := range actionSteps(j) {
			if msg := missingCache(f, a); msg != "" {
				out = append(out, r.at(f, a.Uses.Pos,
					"%s and job %q has no actions/cache step, so dependencies are downloaded on every run", msg, j.ID.Value))
			}
		}
	}
	return out
}
