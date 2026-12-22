package main

import (
	"html"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/rules"
)

func TestEveryRuleHasAPage(t *testing.T) {
	have := map[string]bool{}
	for _, p := range rulePages {
		have[p.Rule] = true
	}
	for _, r := range rules.All() {
		if !have[r.ID()] {
			t.Errorf("no page for %s", r.ID())
		}
	}
}

// The fixes are there to be copied, so each must be a whole workflow that
// minutelint has nothing to say about.
func TestFixesAreClean(t *testing.T) {
	fix := regexp.MustCompile(`(?s)<pre class="fix"><code>(.*?)</code></pre>`)
	for _, p := range rulePages {
		body, err := files.ReadFile("content/" + p.Rule + ".html")
		if err != nil {
			t.Fatal(err)
		}
		blocks := fix.FindAllStringSubmatch(string(body), -1)
		if len(blocks) == 0 {
			t.Errorf("%s: no fix to copy", p.Rule)
		}
		for _, m := range blocks {
			src := strings.ReplaceAll(html.UnescapeString(m[1]), "\r\n", "\n")
			for _, f := range lint.CheckSource("workflow.yml", []byte(src), true, nil).Findings {
				// Only the path filter page needs to show a path filter.
				if f.RuleID == "ML006" && p.Rule != "ML006" {
					continue
				}
				t.Errorf("%s: the fix has a finding: %s %d:%d %s", p.Rule, f.RuleID, f.Line, f.Col, f.Message)
			}
		}
	}
}

// The example on the front page should show a good spread of findings.
func TestExample(t *testing.T) {
	src, err := files.ReadFile("content/example.yml")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range lint.CheckSource("workflow.yml", src, true, nil).Findings {
		seen[f.RuleID] = true
	}
	if len(seen) < 6 || seen[lint.SyntaxRuleID] {
		t.Errorf("example findings: %v", seen)
	}
}

func TestRender(t *testing.T) {
	t.Chdir("../..") // the licences are read from third_party
	out := t.TempDir()
	if err := render(out); err != nil {
		t.Fatal(err)
	}
	goroot := t.TempDir()
	if err := os.WriteFile(filepath.Join(goroot, "LICENSE"), []byte("Go licence"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := licences(out, goroot); err != nil {
		t.Fatal(err)
	}
	sitemap, err := os.ReadFile(filepath.Join(out, "sitemap.xml"))
	if err != nil {
		t.Fatal(err)
	}
	front, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(front), "href=\"./survey/\"") {
		t.Error("the front page does not link to the survey")
	}
	title := regexp.MustCompile(`<title>(.*?)</title>`)
	desc := regexp.MustCompile(`<meta name="description" content="(.*?)">`)
	link := regexp.MustCompile(`(?:href|src)="([^"]*)"`)
	seen := map[string]string{}
	for _, p := range pages() {
		if !strings.Contains(string(sitemap), "<loc>"+baseURL+p.Path+"</loc>") {
			t.Errorf("%q is not in the sitemap", p.Path)
		}
		b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(p.Path), "index.html"))
		if err != nil {
			t.Fatal(err)
		}
		for _, re := range []*regexp.Regexp{title, desc} {
			m := re.FindSubmatch(b)
			if m == nil {
				t.Errorf("%q: no title or description", p.Path)
				continue
			}
			if other, ok := seen[string(m[1])]; ok {
				t.Errorf("%q and %q share %q", p.Path, other, m[1])
			}
			seen[string(m[1])] = p.Path
		}
		if n := len(p.Description); n < 50 || n > 160 {
			t.Errorf("%q: description is %d characters", p.Path, n)
		}
		// Every link within the site must point at a file that exists. The
		// scripts and the wasm are added by scripts/build-site.sh.
		for _, m := range link.FindAllStringSubmatch(string(b), -1) {
			u, _, _ := strings.Cut(m[1], "#")
			if u == "" || strings.Contains(u, "://") || path.Base(u) == "wasm_exec.js" {
				continue
			}
			target := path.Join(p.Path, u)
			if strings.HasSuffix(u, "/") {
				target = path.Join(target, "index.html")
			}
			if _, err := fs.Stat(os.DirFS(out), target); err != nil {
				t.Errorf("%q links to %q, which isn't there", p.Path, m[1])
			}
		}
	}
}
