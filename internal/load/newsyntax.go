package load

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"github.com/rhysd/actionlint"
	"gopkg.in/yaml.v3"
)

// GitHub adds workflow keys faster than actionlint's parser learns them.
// minutelint isn't a validator, so a file that uses them still gets checked
// instead of being reported as broken.
//
// Rules don't see the steps inside a parallel: block, see HasParallelSteps.
var newSyntaxRe = regexp.MustCompile(
	`^unexpected key "queue" for "concurrency" section` +
		`|^unexpected key "cache-mode" for "(workflow|job)" section` +
		`|^unexpected key "(background|wait|wait-all|cancel|parallel)" for step ` +
		// GitHub accepts an anchor that nothing refers to.
		`|^anchor "[^"]*" is defined but not used`)

// actionlint's message for a step with neither run: nor uses:.
const noExecPrefix = `step must run script with "run" section or run action with "uses" section`

// Step keys that stand in for run: and uses:.
var controlSteps = []string{"wait", "wait-all", "cancel", "parallel"}

// dropNewSyntax removes parse errors that only come from syntax newer than
// the parser.
func dropNewSyntax(root *yaml.Node, errs []*actionlint.Error) []*actionlint.Error {
	control := map[int]bool{} // lines where a control step starts
	for _, job := range values(child(root, "jobs")) {
		steps := child(job, "steps")
		if steps == nil {
			continue
		}
		for _, step := range steps.Content {
			for _, k := range controlSteps {
				if child(step, k) != nil {
					control[step.Line] = true
				}
			}
		}
	}
	var out []*actionlint.Error
	for _, e := range errs {
		if newSyntaxRe.MatchString(e.Message) || (strings.HasPrefix(e.Message, noExecPrefix) && control[e.Line]) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// child returns the value of key in a mapping, following an alias, or nil.
func child(n *yaml.Node, key string) *yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if strings.EqualFold(n.Content[i].Value, key) {
			return n.Content[i+1]
		}
	}
	return nil
}

// values returns the values of a mapping.
func values(n *yaml.Node) []*yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	var out []*yaml.Node
	for i := 1; i < len(n.Content); i += 2 {
		out = append(out, n.Content[i])
	}
	return out
}

// root returns the top-level mapping of a YAML document, or nil.
func root(src []byte) *yaml.Node {
	var doc yaml.Node
	if yaml.Unmarshal(src, &doc) != nil || len(doc.Content) == 0 {
		return nil
	}
	return doc.Content[0]
}

// tree returns the YAML root, parsed once: rules ask per job, and some files
// are huge.
func (f *File) tree() *yaml.Node {
	if !f.parsed {
		f.yamlRoot, f.parsed = root(f.Source), true
	}
	return f.yamlRoot
}

// HasParallelSteps reports whether a job has a parallel: block. The parser
// doesn't see the steps inside it, so a rule that concludes something from
// what a job does not contain has to leave such a job alone.
func (f *File) HasParallelSteps(job string) bool {
	if !bytes.Contains(f.Source, []byte("parallel")) {
		return false
	}
	steps := child(child(child(f.tree(), "jobs"), job), "steps")
	if steps == nil {
		return false
	}
	return slices.ContainsFunc(steps.Content, func(s *yaml.Node) bool { return child(s, "parallel") != nil })
}

// QueuesRuns reports whether a concurrency block has queue: max, which lets
// more than one run wait. job is a job ID, or "" for the workflow's block.
// GitHub rejects it together with cancel-in-progress: true.
func (f *File) QueuesRuns(job string) bool {
	if !bytes.Contains(f.Source, []byte("queue")) {
		return false
	}
	n := f.tree()
	if job != "" {
		n = child(child(n, "jobs"), job)
	}
	q := child(child(n, "concurrency"), "queue")
	return q != nil && q.Value == "max"
}
