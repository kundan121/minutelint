// Command gen writes the minutelint website: the try-it page and one page per
// rule. The browser build of the linter goes into the same directory, see
// scripts/build-site.sh.
//
//	go run ./site/gen -out bin/site
package main

import (
	"bytes"
	"embed"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/kundan121/minutelint/internal/rules"
)

// baseURL is where GitHub Pages serves the site.
const baseURL = "https://kundan121.github.io/minutelint/"

//go:embed content assets layout.html
var files embed.FS

type page struct {
	// Path is the page's directory under the site root, "" for the front page.
	Path string
	// Title is the <title>, Heading the <h1>.
	Title, Heading, Description string
	// Content is the file in content/ with the page's body.
	Content string
	// Rule is set on rule pages.
	Rule string
	// App loads the linter.
	App bool
}

var rulePages = []page{
	{Rule: "ML001", Heading: "What is the default GitHub Actions timeout?",
		Title:       "GitHub Actions default timeout: 360 minutes",
		Description: "A GitHub Actions job without timeout-minutes can run for 360 minutes. How to set a timeout, and how to pick the number."},
	{Rule: "ML002", Heading: "How do I cancel old runs when I push a new commit?",
		Title:       "Cancel old GitHub Actions runs on a new push",
		Description: "Add a concurrency group with cancel-in-progress so a new push to a pull request stops the run that is already out of date."},
	{Rule: "ML003", Heading: "Why does my workflow run twice on a pull request?",
		Title:       "GitHub Actions runs twice on push and pull_request",
		Description: "A workflow with both push and pull_request runs twice for every commit on a pull request branch. Limit push to your main branch."},
	{Rule: "ML004", Heading: "How do I cache dependencies in GitHub Actions?",
		Title:       "Cache npm, pip, Go and Maven dependencies in GitHub Actions",
		Description: "The setup actions can cache dependencies for you. Which ones do it by default, which need a cache input, and when to skip it."},
	{Rule: "ML005", Heading: "Do macOS and Windows runners cost more than Linux?",
		Title:       "GitHub Actions macOS and Windows runner cost",
		Description: "macOS and Windows minutes cost more than Linux minutes on GitHub-hosted runners. Move jobs that don't need them to ubuntu-latest."},
	{Rule: "ML006", Heading: "How do I skip GitHub Actions for README and docs changes?",
		Title:       "Skip GitHub Actions for docs-only changes",
		Description: "Use paths-ignore so a README typo doesn't run your tests, and watch out for required status checks."},
	{Rule: "ML007", Heading: "How many jobs does my GitHub Actions matrix create?",
		Title:       "GitHub Actions matrix: how many jobs it creates",
		Description: "A matrix multiplies its rows, and every job is billed on its own. How to count the jobs and cut the ones you don't need."},
	{Rule: "ML008", Heading: "How often should a scheduled workflow run?",
		Title:       "GitHub Actions schedule: how often cron can run",
		Description: "A short cron interval starts hundreds of runs a day. The limits on schedule, and how to stop forks running it."},
	{Rule: "ML009", Heading: "Do I need fetch-depth: 0 in actions/checkout?",
		Title:       "actions/checkout fetch-depth: 0, and when you need it",
		Description: "actions/checkout fetches one commit by default. fetch-depth: 0 downloads the whole history, which most build and test jobs don't use."},
	{Rule: "ML010", Heading: "What timeout-minutes value should I use?",
		Title:       "Choosing timeout-minutes for a GitHub Actions job",
		Description: "A timeout far above the job's normal run time doesn't protect you. How to pick a value from your own run history."},
}

func pages() []page {
	ps := []page{
		{Title: "Check a GitHub Actions workflow for wasted minutes | minutelint",
			Heading:     "Paste your workflow, see what wastes minutes",
			Description: "Paste a GitHub Actions workflow and see what wastes minutes. It runs in your browser, so the file is not uploaded.",
			Content:     "index.html", App: true},
		{Path: "rules/", Title: "GitHub Actions cost rules | minutelint",
			Heading:     "Ten ways a workflow wastes minutes",
			Description: "The ten things minutelint checks in a GitHub Actions workflow, each with a fix and the cases where you should leave it alone.",
			Content:     "rules.html"},
		{Path: "survey/", Title: "What 1,000 popular repos leave running on GitHub Actions | minutelint",
			Heading:     "What 1,000 popular repos leave running on GitHub Actions",
			Description: "I ran minutelint 0.1.1 over the workflow files of 1,000 popular public repos on 22 December 2026. This is what it found.",
			Content:     "survey.html"},
	}
	for _, p := range rulePages {
		p.Path = "rules/" + p.Rule + "/"
		p.Content = p.Rule + ".html"
		p.Title += " | minutelint"
		ps = append(ps, p)
	}
	return ps
}

type ruleRow struct {
	ID, Name, Severity, Heading string
}

type data struct {
	page
	// Root is the relative path from the page to the site root.
	Root, URL, Image string
	Body             template.HTML
	Example          string
	Name, Severity   string
	Rules            []ruleRow
}

func render(out string) error {
	layout, err := template.ParseFS(files, "layout.html")
	if err != nil {
		return err
	}
	example, err := files.ReadFile("content/example.yml")
	if err != nil {
		return err
	}
	var rows []ruleRow
	for _, p := range rulePages {
		r, ok := rules.Lookup(p.Rule)
		if !ok {
			return fmt.Errorf("page for unknown rule %s", p.Rule)
		}
		rows = append(rows, ruleRow{r.ID(), r.Name(), r.DefaultSeverity().String(), p.Heading})
	}
	var sitemap strings.Builder
	sitemap.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, p := range pages() {
		body, err := files.ReadFile("content/" + p.Content)
		if err != nil {
			return err
		}
		d := data{
			page:    p,
			Root:    strings.Repeat("../", strings.Count(p.Path, "/")),
			URL:     baseURL + p.Path,
			Image:   baseURL + "share.png",
			Body:    template.HTML(body), // our own files
			Example: string(example),
			Rules:   rows,
		}
		if d.Root == "" {
			d.Root = "./"
		}
		if r, ok := rules.Lookup(p.Rule); ok {
			d.Name, d.Severity = r.Name(), r.DefaultSeverity().String()
		}
		var b bytes.Buffer
		if err := layout.Execute(&b, d); err != nil {
			return fmt.Errorf("%s: %w", p.Content, err)
		}
		if err := write(out, p.Path+"index.html", b.Bytes()); err != nil {
			return err
		}
		fmt.Fprintf(&sitemap, "  <url><loc>%s</loc></url>\n", d.URL)
	}
	sitemap.WriteString("</urlset>\n")
	if err := write(out, "sitemap.xml", []byte(sitemap.String())); err != nil {
		return err
	}
	return fs.WalkDir(files, "assets", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		return write(out, path.Base(p), b)
	})
}

// licences writes one page with the licence of everything compiled into the
// files the site serves: the Go runtime and the linter's dependencies.
func licences(out, goroot string) error {
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">" +
		"<title>Third-party licences | minutelint</title><link rel=\"stylesheet\" href=\"style.css\"></head><body><main>\n<h1>Third-party licences</h1>\n" +
		"<p>The browser build contains the Go runtime (including wasm_exec.js) and these libraries.</p>\n")
	add := func(name, file string) error {
		text, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "<h2>%s</h2>\n<pre>%s</pre>\n", template.HTMLEscapeString(name), template.HTMLEscapeString(string(text)))
		return nil
	}
	if err := add("Go", filepath.Join(goroot, "LICENSE")); err != nil {
		return err
	}
	const dir = "third_party/licenses"
	err := filepath.WalkDir(filepath.FromSlash(dir), func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		name := strings.TrimPrefix(filepath.ToSlash(p), dir+"/")
		return add(path.Dir(name)+" ("+path.Base(name)+")", p)
	})
	if err != nil {
		return err
	}
	b.WriteString("</main></body></html>\n")
	return write(out, "licenses.html", []byte(b.String()))
}

func write(out, name string, b []byte) error {
	p := filepath.Join(out, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

func main() {
	out := flag.String("out", "bin/site", "directory to write the site to")
	goroot := flag.String("goroot", "", "Go installation the browser build came from (for its licence)")
	flag.Parse()
	if err := render(*out); err != nil {
		log.Fatal(err)
	}
	if err := licences(*out, *goroot); err != nil {
		log.Fatal(err)
	}
}
