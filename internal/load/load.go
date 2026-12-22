// Package load finds GitHub Actions workflow files and parses them with
// actionlint's parser, which keeps line and column positions for every node.
package load

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rhysd/actionlint"
	"gopkg.in/yaml.v3"
)

// File is one parsed workflow file.
type File struct {
	// Path is the path the file was read from.
	Path string
	// Source is the raw file content. Rules use it for things the AST drops,
	// such as comments.
	Source []byte
	// Workflow is the parsed syntax tree. It can be partial when the file has
	// syntax errors, and nil when the YAML itself is broken.
	Workflow *actionlint.Workflow
	// Errors are parse errors reported by actionlint.
	Errors []*actionlint.Error
	// HasDocs says whether the repo has docs, for callers that have the
	// source but no repo on disk. Nil means "look next to Path".
	HasDocs *bool

	lines    []string
	yamlRoot *yaml.Node
	parsed   bool
}

// Lines returns the source split into lines. Index 0 is line 1.
func (f *File) Lines() []string {
	if f.lines == nil {
		f.lines = strings.Split(strings.ReplaceAll(string(f.Source), "\r\n", "\n"), "\n")
	}
	return f.lines
}

// Line returns source line n (1-based), or "" if n is out of range.
func (f *File) Line(n int) string {
	lines := f.Lines()
	if n < 1 || n > len(lines) {
		return ""
	}
	return lines[n-1]
}

// RepoRoot returns the repository root for a file inside .github/workflows.
// For files anywhere else it returns false: rules that need to look at the
// repo (ML006) then stay quiet.
func (f *File) RepoRoot() (string, bool) {
	dir := filepath.Dir(f.Path)
	if !isWorkflowsDir(dir) {
		return "", false
	}
	return filepath.Dir(filepath.Dir(dir)), true
}

// Find returns workflow files for a path given on the command line.
//
//   - a file is returned as is
//   - a directory that has .github/workflows is searched there
//   - a repo root (it has .git or .github) without .github/workflows gives
//     no files, so docker-compose.yml and friends aren't mistaken for workflows
//   - any other directory is searched directly (not recursively), and only
//     files with a top-level jobs: key are returned
//
// Only *.yml and *.yaml files are returned, sorted by path.
func Find(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	if isDir(filepath.Join(path, ".github", "workflows")) {
		return listYAML(filepath.Join(path, ".github", "workflows"), false)
	}
	if isWorkflowsDir(path) {
		return listYAML(path, false)
	}
	// .git is a file in worktrees and submodules, so only check it exists.
	if exists(filepath.Join(path, ".git")) || isDir(filepath.Join(path, ".github")) {
		return nil, nil
	}
	return listYAML(path, true)
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// isWorkflowsDir reports whether dir is itself a .github/workflows dir.
func isWorkflowsDir(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	return filepath.Base(abs) == "workflows" && filepath.Base(filepath.Dir(abs)) == ".github"
}

var jobsKeyRe = regexp.MustCompile(`(?m)^jobs\s*:`)

// listYAML lists *.yml/*.yaml files in dir. With sniff, it keeps only files
// that look like workflows (a top-level jobs: key).
func listYAML(dir string, sniff bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !isWorkflowName(e.Name()) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if sniff {
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, err
			}
			if !jobsKeyRe.Match(b) {
				continue
			}
		}
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

func isWorkflowName(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".yml" || ext == ".yaml"
}

// ReadFile reads and parses one workflow file.
func ReadFile(path string) (*File, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("workflow file not found: %s", path)
		}
		return nil, err
	}
	return Parse(path, src), nil
}

// Parse parses workflow source. It never fails outright: parse problems are
// returned in File.Errors so the caller can decide what to do with them.
func Parse(path string, src []byte) *File {
	wf, errs := actionlint.Parse(src)
	if len(errs) > 0 {
		errs = dropNewSyntax(root(src), errs)
	}
	for _, e := range errs {
		e.Filepath = path
	}
	return &File{Path: path, Source: src, Workflow: wf, Errors: errs}
}
