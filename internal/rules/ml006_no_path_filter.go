package rules

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

type noPathFilterRule struct{ meta }

var noPathFilter = &noPathFilterRule{meta{
	id:       "ML006",
	name:     "no-path-filter",
	severity: SeverityInfo,
	summary:  "push/pull_request without paths filters in a repo with docs",
	why: "Without paths or paths-ignore, a commit that only touches README.md or docs/ " +
		"runs the whole workflow, even though none of the code changed.",
}}

// hasDocs reports whether the repo has a docs/ dir or a top-level *.md file.
func hasDocs(root string) bool {
	if st, err := os.Stat(filepath.Join(root, "docs")); err == nil && st.IsDir() {
		return true
	}
	md, _ := filepath.Glob(filepath.Join(root, "*.md"))
	return len(md) > 0
}

// Things that mean the workflow is about docs, so docs changes should run it.
var docsTools = []string{
	"mkdocs", "sphinx", "docusaurus", "vitepress", "mdbook", "hugo", "jekyll",
	"markdownlint", "lychee", "vale ", "typedoc", "javadoc", "godoc", "pdoc", "doxygen",
}

func isDocsWorkflow(f *load.File) bool {
	w := f.Workflow
	if strings.Contains(strings.ToLower(filepath.Base(f.Path)), "doc") ||
		(w.Name != nil && strings.Contains(strings.ToLower(w.Name.Value), "doc")) {
		return true
	}
	for _, j := range jobs(w) {
		if strings.Contains(strings.ToLower(j.ID.Value), "doc") {
			return true
		}
		for _, s := range j.Steps {
			var text string
			switch e := s.Exec.(type) {
			case *actionlint.ExecRun:
				if e.Run != nil {
					text = e.Run.Value
				}
			case *actionlint.ExecAction:
				if e.Uses != nil {
					text = e.Uses.Value
				}
			}
			text = strings.ToLower(text) + " "
			for _, tool := range docsTools {
				if strings.Contains(text, tool) {
					return true
				}
			}
		}
	}
	return false
}

func (r *noPathFilterRule) Check(f *load.File, _ Settings) []Finding {
	root, ok := f.RepoRoot()
	if !ok || !hasDocs(root) || isDocsWorkflow(f) {
		return nil
	}
	for _, e := range f.Workflow.On {
		h, ok := e.(*actionlint.WebhookEvent)
		if !ok || h.Hook == nil {
			continue
		}
		switch h.Hook.Value {
		case "push":
			// A tags-only push never runs for docs commits on branches.
			if h.Branches == nil && h.BranchesIgnore == nil && (h.Tags != nil || h.TagsIgnore != nil) {
				continue
			}
		case "pull_request", "pull_request_target":
		default:
			continue
		}
		if h.Paths != nil || h.PathsIgnore != nil {
			continue
		}
		return []Finding{r.at(f, h.Hook.Pos,
			"%s has no paths or paths-ignore filter, so docs-only changes run the whole workflow; try paths-ignore: ['**.md', 'docs/**']",
			h.Hook.Value)}
	}
	return nil
}
