package fix

import (
	"fmt"
	"strings"
)

const diffContext = 3

// Diff returns a unified diff from before to after with 3 lines of context, or
// "" if they're equal. Workflow files are small, so a plain LCS table is
// fine.
func Diff(name string, before, after []byte) string {
	if string(before) == string(after) {
		return ""
	}
	a := diffLines(before)
	b := diffLines(after)

	// lcs[i][j] = length of the longest common subsequence of a[i:], b[j:].
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}

	type op struct {
		kind byte // ' ', '-', '+'
		text string
		ai   int // line index in a before this op
		bi   int // line index in b before this op
	}
	var ops []op
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			ops = append(ops, op{' ', a[i], i, j})
			i++
			j++
		case i < len(a) && (j == len(b) || lcs[i+1][j] >= lcs[i][j+1]):
			ops = append(ops, op{'-', a[i], i, j})
			i++
		default:
			ops = append(ops, op{'+', b[j], i, j})
			j++
		}
	}

	var sb strings.Builder
	name = strings.TrimLeft(name, "/") // a//tmp/x.yml reads badly
	fmt.Fprintf(&sb, "--- a/%s\n+++ b/%s\n", name, name)
	for k := 0; k < len(ops); {
		if ops[k].kind == ' ' {
			k++
			continue
		}
		// Hunk: back up for context, then run until diffContext*2 unchanged
		// lines in a row (or the end).
		start := max(0, k-diffContext)
		end := k
		for end < len(ops) {
			if ops[end].kind != ' ' {
				end++
				continue
			}
			run := 0
			for end+run < len(ops) && ops[end+run].kind == ' ' {
				run++
			}
			if end+run == len(ops) || run > 2*diffContext {
				end += min(run, diffContext)
				break
			}
			end += run
		}
		var na, nb int
		for _, o := range ops[start:end] {
			if o.kind != '+' {
				na++
			}
			if o.kind != '-' {
				nb++
			}
		}
		fmt.Fprintf(&sb, "@@ -%s +%s @@\n", hunkRange(ops[start].ai, na), hunkRange(ops[start].bi, nb))
		for _, o := range ops[start:end] {
			sb.WriteByte(o.kind)
			text, last := strings.CutSuffix(o.text, noEOL)
			sb.WriteString(text)
			sb.WriteByte('\n')
			if last {
				sb.WriteString("\\ No newline at end of file\n")
			}
		}
		k = end
	}
	return sb.String()
}

// noEOL marks a last line that has no newline after it. It can't occur in a
// real line, and it makes "x" at the end of a file differ from "x\n", the way
// diff -u treats them.
const noEOL = "\x00no newline"

func diffLines(b []byte) []string {
	s := splitLines(b)
	if !s.trailing && len(s.l) > 0 {
		s.l[len(s.l)-1] += noEOL
	}
	return s.l
}

// hunkRange formats "start,count" the way diff -u does: 1-based, and an
// empty range points at the line before.
func hunkRange(start, count int) string {
	if count == 0 {
		return fmt.Sprintf("%d,0", start)
	}
	if count == 1 {
		return fmt.Sprintf("%d", start+1)
	}
	return fmt.Sprintf("%d,%d", start+1, count)
}
