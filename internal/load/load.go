// Package load finds GitHub Actions workflow files and parses them with
// actionlint's parser, which keeps line and column positions for every node.
package load

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rhysd/actionlint"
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
}

// Lines returns the source split into lines. Index 0 is line 1.
func (f *File) Lines() []string {
	return strings.Split(strings.ReplaceAll(string(f.Source), "\r\n", "\n"), "\n")
}

// Find returns workflow files for a path given on the command line.
//
//   - a file is returned as is
//   - a directory that has .github/workflows is searched there
//   - any other directory is searched directly (not recursively)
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
	dir := path
	wf := filepath.Join(path, ".github", "workflows")
	if st, err := os.Stat(wf); err == nil && st.IsDir() {
		dir = wf
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !isWorkflowName(e.Name()) {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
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
	for _, e := range errs {
		e.Filepath = path
	}
	return &File{Path: path, Source: src, Workflow: wf, Errors: errs}
}
