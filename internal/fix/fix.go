// Package fix applies the safe autofixes: timeout-minutes for ML001 and a
// concurrency block for ML002.
//
// Fixes are line insertions (and, for a one-line concurrency: value, one
// line replaced) computed from yaml.v3 node positions. The rest of the file
// is left byte for byte as it was, so comments, blank lines, quoting and
// indentation survive. The result is parsed again before it's used, and
// apart from the added keys it must decode to the same values as the
// original. If either check fails, the file is left alone.
package fix

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/rhysd/actionlint"
	"gopkg.in/yaml.v3"

	"github.com/kundan121/minutelint/internal/load"
	"github.com/kundan121/minutelint/internal/rules"
)

// Fixable lists the rules this package can fix.
var Fixable = []string{"ML001", "ML002"}

// Options tunes the fixes.
type Options struct {
	// TimeoutMinutes is the value added for ML001.
	TimeoutMinutes int
}

// Change is one applied fix.
type Change struct {
	RuleID string
	Line   int // line of the finding in the original file
	Desc   string
}

// Skip is a finding that was left alone, with the reason.
type Skip struct {
	RuleID string
	Line   int
	Reason string
}

// Result is the outcome for one file.
type Result struct {
	Path    string
	Old     []byte
	New     []byte // equals Old when nothing changed
	Changes []Change
	Skipped []Skip
}

// Changed reports whether any fix was applied.
func (r *Result) Changed() bool { return len(r.Changes) > 0 }

// edit replaces lines [start, end) (0-based) with repl. start == end inserts.
type edit struct {
	start, end int
	repl       []string
}

// File fixes the ML001 and ML002 findings in fs, which must come from f.
// Findings for other rules are ignored.
func File(f *load.File, fs []rules.Finding, opts Options) (*Result, error) {
	res := &Result{Path: f.Path, Old: f.Source, New: f.Source}
	var todo []rules.Finding
	for _, fd := range fs {
		if slices.Contains(Fixable, fd.RuleID) && fd.Severity != rules.SeverityNone {
			todo = append(todo, fd)
		}
	}
	if len(todo) == 0 {
		return res, nil
	}
	if f.Workflow == nil || len(f.Errors) > 0 {
		return res, errors.New("file doesn't parse, not fixing it")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(f.Source, &doc); err != nil {
		return res, fmt.Errorf("yaml: %w", err)
	}
	if len(doc.Content) != 1 || !blockMapping(doc.Content[0]) {
		for _, fd := range todo {
			res.Skipped = append(res.Skipped, Skip{fd.RuleID, fd.Line, "the workflow isn't a block mapping"})
		}
		return res, nil
	}
	root := doc.Content[0]
	src := splitLines(f.Source)

	var edits []edit
	var fixedJobs []string
	fixedConc := false
	for _, fd := range todo {
		var e *edit
		var desc, why, job string
		switch fd.RuleID {
		case "ML001":
			e, job, desc, why = fixTimeout(src, root, fd, opts.TimeoutMinutes)
		case "ML002":
			if job := keepsRuns(f); job != "" {
				why = fmt.Sprintf("job %q has its own concurrency that doesn't cancel, and a workflow-level block would cancel its run too", job)
				break
			}
			e, desc, why = fixConcurrency(src, root, f.Workflow)
		}
		if e == nil {
			res.Skipped = append(res.Skipped, Skip{fd.RuleID, fd.Line, why})
			continue
		}
		if fd.RuleID == "ML001" {
			fixedJobs = append(fixedJobs, job)
		} else {
			fixedConc = true
		}
		edits = append(edits, *e)
		res.Changes = append(res.Changes, Change{fd.RuleID, fd.Line, desc})
	}
	sort.SliceStable(res.Changes, func(i, j int) bool { return res.Changes[i].Line < res.Changes[j].Line })
	sort.SliceStable(res.Skipped, func(i, j int) bool { return res.Skipped[i].Line < res.Skipped[j].Line })
	if len(edits) == 0 {
		return res, nil
	}
	out, err := apply(src, edits)
	if err != nil {
		return res, err
	}
	check := load.Parse(f.Path, out)
	if check.Workflow == nil || len(check.Errors) > 0 {
		msg := "unknown error"
		if len(check.Errors) > 0 {
			msg = check.Errors[0].Error()
		}
		return &Result{Path: f.Path, Old: f.Source, New: f.Source},
			fmt.Errorf("the fixed file doesn't parse (%s), left it alone; please report this", msg)
	}
	if err := verify(f.Source, out, fixedJobs, fixedConc); err != nil {
		return &Result{Path: f.Path, Old: f.Source, New: f.Source},
			fmt.Errorf("the fix didn't come out as planned (%w), left the file alone; please report this", err)
	}
	res.New = out
	return res, nil
}

// verify checks that out means the same as old once the keys the fixes
// added are taken out again, and that those keys are really there. A line
// that landed inside a multi-line string, for example, parses fine but
// changes a value, and this catches it.
func verify(old, out []byte, jobs []string, conc bool) error {
	var a, b map[string]any
	if err := yaml.Unmarshal(old, &a); err != nil {
		return err
	}
	if err := yaml.Unmarshal(out, &b); err != nil {
		return err
	}
	for _, name := range jobs {
		js, _ := b["jobs"].(map[string]any)
		job, _ := js[name].(map[string]any)
		if _, ok := job["timeout-minutes"]; !ok {
			return fmt.Errorf("job %q has no timeout-minutes", name)
		}
		delete(job, "timeout-minutes")
	}
	if conc {
		c, _ := b["concurrency"].(map[string]any)
		if _, ok := c["cancel-in-progress"]; !ok {
			return errors.New("concurrency has no cancel-in-progress")
		}
		delete(c, "cancel-in-progress")
		switch oc, had := a["concurrency"]; {
		case !had:
			delete(b, "concurrency")
		case oc == nil:
			return errors.New("concurrency was empty")
		default:
			if _, isMap := oc.(map[string]any); !isMap {
				// concurrency: <group> became a block with that group.
				if len(c) != 1 {
					return errors.New("concurrency block has extra keys")
				}
				b["concurrency"] = c["group"]
			}
		}
	}
	if !reflect.DeepEqual(a, b) {
		return errors.New("other values in the file changed")
	}
	return nil
}

// endsOnLine reports whether key's scalar value starts and ends on key's
// line. That line on its own must parse to the same key and value; a quoted
// or plain scalar that carries on over the next lines doesn't.
func endsOnLine(src *lines, key, val *yaml.Node) bool {
	idx := key.Line - 1
	if idx < 0 || idx >= len(src.l) || val.Line != key.Line {
		return false
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(strings.TrimLeft(src.l[idx], " ")), &doc) != nil || len(doc.Content) != 1 {
		return false
	}
	m := doc.Content[0]
	return m.Kind == yaml.MappingNode && len(m.Content) == 2 &&
		m.Content[0].Value == key.Value &&
		m.Content[1].Kind == yaml.ScalarNode && m.Content[1].Value == val.Value
}

func blockMapping(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.MappingNode && n.Style&yaml.FlowStyle == 0
}

// get returns the key and value nodes for key in a mapping.
func get(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

// insertBefore returns the 0-based line to insert at so that new lines go
// just above key, and above any comment lines sitting directly on top of it
// at the same indentation (those belong to key). ok is false if key doesn't
// start its own line.
func insertBefore(src *lines, key *yaml.Node) (int, bool) {
	idx, indent := key.Line-1, key.Column-1
	if idx < 0 || idx >= len(src.l) || len(src.l[idx]) < indent || strings.TrimSpace(src.l[idx][:indent]) != "" {
		return 0, false
	}
	for idx > 0 {
		prev := src.l[idx-1]
		t := strings.TrimLeft(prev, " ")
		if !strings.HasPrefix(t, "#") || len(prev)-len(t) != indent {
			break
		}
		idx--
	}
	return idx, true
}

// fixTimeout adds timeout-minutes to the job whose key is on fd's line. It
// goes above steps: (or the job's first key if there's no steps:), at the
// indentation of the job's other keys.
func fixTimeout(src *lines, root *yaml.Node, fd rules.Finding, minutes int) (e *edit, job, desc, why string) {
	_, jobs := get(root, "jobs")
	if !blockMapping(jobs) {
		return nil, "", "", "jobs isn't a block mapping"
	}
	var key, val *yaml.Node
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		if jobs.Content[i].Line == fd.Line {
			key, val = jobs.Content[i], jobs.Content[i+1]
			break
		}
	}
	if key == nil {
		return nil, "", "", "couldn't find the job"
	}
	if !blockMapping(val) || len(val.Content) == 0 {
		return nil, "", "", fmt.Sprintf("job %q isn't a block mapping", key.Value)
	}
	anchor := val.Content[0]
	if k, _ := get(val, "steps"); k != nil {
		anchor = k
	}
	idx, ok := insertBefore(src, anchor)
	if !ok {
		return nil, "", "", fmt.Sprintf("job %q has an unusual layout", key.Value)
	}
	line := strings.Repeat(" ", anchor.Column-1) + fmt.Sprintf("timeout-minutes: %d", minutes)
	return &edit{idx, idx, []string{line}}, key.Value,
		fmt.Sprintf("added timeout-minutes: %d to job %q", minutes, key.Value), ""
}

const concurrencyGroup = "${{ github.workflow }}-${{ github.ref }}"

// keepsRuns returns a job whose own concurrency block doesn't cancel, or "".
// That includes leaving cancel-in-progress out, which means false: deploy jobs
// often rely on it.
func keepsRuns(f *load.File) string {
	var ids []string
	for _, j := range f.Workflow.Jobs {
		c := j.Concurrency
		if c == nil || j.ID == nil {
			continue
		}
		if c.CancelInProgress == nil || c.CancelInProgress.Expression == nil && !c.CancelInProgress.Value || f.QueuesRuns(j.ID.Value) {
			ids = append(ids, j.ID.Value)
		}
	}
	slices.Sort(ids)
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

// cancelValue is true when the workflow only runs on PR events. Otherwise
// it's an expression, so pushes to the default branch aren't cancelled.
func cancelValue(w *actionlint.Workflow) string {
	var prHook string
	onlyPR := true
	for _, e := range w.On {
		h, ok := e.(*actionlint.WebhookEvent)
		if ok && h.Hook != nil && (h.Hook.Value == "pull_request" || h.Hook.Value == "pull_request_target") {
			if prHook == "" {
				prHook = h.Hook.Value
			}
			continue
		}
		onlyPR = false
	}
	if onlyPR || prHook == "" {
		return "true"
	}
	return "${{ github.event_name == '" + prHook + "' }}"
}

// childIndent guesses the file's indentation step from the jobs mapping.
func childIndent(root *yaml.Node) int {
	k, jobs := get(root, "jobs")
	if k != nil && blockMapping(jobs) && len(jobs.Content) > 0 {
		if d := jobs.Content[0].Column - k.Column; d > 0 {
			return d
		}
	}
	return 2
}

// fixConcurrency adds a workflow-level concurrency block, or the missing
// cancel-in-progress to an existing one.
func fixConcurrency(src *lines, root *yaml.Node, w *actionlint.Workflow) (*edit, string, string) {
	cancel := cancelValue(w)
	step := strings.Repeat(" ", childIndent(root))
	key, val := get(root, "concurrency")

	if key == nil {
		jobsKey, _ := get(root, "jobs")
		if jobsKey == nil {
			return nil, "", "no jobs key"
		}
		idx, ok := insertBefore(src, jobsKey)
		if !ok {
			return nil, "", "unusual layout"
		}
		ind := strings.Repeat(" ", jobsKey.Column-1)
		block := []string{
			ind + "concurrency:",
			ind + step + "group: " + concurrencyGroup,
			ind + step + "cancel-in-progress: " + cancel,
		}
		// Keep the file's habit of blank lines between top-level keys.
		if idx > 0 && strings.TrimSpace(src.l[idx-1]) == "" {
			block = append(block, "")
		}
		return &edit{idx, idx, block}, "added a concurrency block that cancels superseded runs", ""
	}

	switch {
	case blockMapping(val):
		if k, v := get(val, "cancel-in-progress"); k != nil {
			return nil, "", fmt.Sprintf("cancel-in-progress is set to %q on purpose, left as is", v.Value)
		}
		if len(val.Content) == 0 {
			return nil, "", "empty concurrency block"
		}
		lastKey, lastVal := val.Content[len(val.Content)-2], val.Content[len(val.Content)-1]
		if lastVal.Kind != yaml.ScalarNode || lastVal.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 ||
			!endsOnLine(src, lastKey, lastVal) {
			return nil, "", "unusual concurrency layout"
		}
		line := strings.Repeat(" ", lastKey.Column-1) + "cancel-in-progress: " + cancel
		return &edit{lastKey.Line, lastKey.Line, []string{line}}, "added cancel-in-progress to the concurrency block", ""

	case val.Kind == yaml.ScalarNode && val.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 &&
		endsOnLine(src, key, val):
		// concurrency: some-group  ->  a mapping with that group.
		idx := key.Line - 1
		text := src.l[idx]
		runes := []rune(text)
		if val.Column < 1 || val.Column-1 > len(runes) {
			return nil, "", "unusual concurrency layout"
		}
		value, comment := string(runes[val.Column-1:]), ""
		for _, c := range []string{val.LineComment, key.LineComment} {
			if c == "" {
				continue
			}
			if i := strings.LastIndex(value, c); i >= 0 {
				value, comment = strings.TrimRight(value[:i], " \t"), " "+c
			}
		}
		ind := strings.Repeat(" ", key.Column-1)
		return &edit{idx, idx + 1, []string{
			ind + "concurrency:" + comment,
			ind + step + "group: " + value,
			ind + step + "cancel-in-progress: " + cancel,
		}}, "turned concurrency into a block with cancel-in-progress", ""
	}
	return nil, "", "unusual concurrency layout"
}

// lines is a file split into lines, remembering its line ending and whether
// it ended with one.
type lines struct {
	l        []string
	eol      string
	trailing bool
}

func splitLines(b []byte) *lines {
	s := string(b)
	out := &lines{eol: "\n"}
	if strings.Contains(s, "\r\n") {
		out.eol = "\r\n"
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	if strings.HasSuffix(s, "\n") {
		out.trailing = true
		s = strings.TrimSuffix(s, "\n")
	}
	if s != "" || !out.trailing {
		out.l = strings.Split(s, "\n")
	} else {
		out.l = []string{""}
	}
	return out
}

func (s *lines) join(l []string) []byte {
	var b bytes.Buffer
	b.WriteString(strings.Join(l, s.eol))
	if s.trailing {
		b.WriteString(s.eol)
	}
	return b.Bytes()
}

func apply(src *lines, edits []edit) ([]byte, error) {
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	for i := 1; i < len(edits); i++ {
		if edits[i].start < edits[i-1].end {
			return nil, errors.New("overlapping fixes")
		}
	}
	var out []string
	pos := 0
	for _, e := range edits {
		out = append(out, src.l[pos:e.start]...)
		out = append(out, e.repl...)
		pos = e.end
	}
	out = append(out, src.l[pos:]...)
	return src.join(out), nil
}
