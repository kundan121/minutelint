package report

import (
	"encoding/json"
	"io"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/rules"
)

const (
	sarifSchema  = "https://docs.oasis-open.org/sarif/sarif/v2.1.0/errata01/os/schemas/sarif-schema-2.1.0.json"
	sarifVersion = "2.1.0"
	infoURI      = "https://github.com/kundan121/minutelint"
	ruleDocURI   = "https://kundan121.github.io/minutelint/rules/"
)

// The subset of SARIF 2.1.0 that minutelint writes. Field names follow the
// spec; see internal/report/testdata/sarif-schema-2.1.0.json.
type (
	sarifLog struct {
		Schema  string     `json:"$schema"`
		Version string     `json:"version"`
		Runs    []sarifRun `json:"runs"`
	}
	sarifRun struct {
		Tool    sarifTool     `json:"tool"`
		Results []sarifResult `json:"results"`
	}
	sarifTool struct {
		Driver sarifDriver `json:"driver"`
	}
	sarifDriver struct {
		Name           string      `json:"name"`
		Version        string      `json:"version,omitempty"`
		InformationURI string      `json:"informationUri"`
		Rules          []sarifRule `json:"rules"`
	}
	sarifRule struct {
		ID                   string         `json:"id"`
		Name                 string         `json:"name"`
		ShortDescription     sarifMessage   `json:"shortDescription"`
		HelpURI              string         `json:"helpUri,omitempty"`
		DefaultConfiguration sarifRuleLevel `json:"defaultConfiguration"`
	}
	sarifRuleLevel struct {
		Level string `json:"level"`
	}
	sarifMessage struct {
		Text string `json:"text"`
	}
	sarifResult struct {
		RuleID     string          `json:"ruleId"`
		RuleIndex  int             `json:"ruleIndex"`
		Level      string          `json:"level"`
		Message    sarifMessage    `json:"message"`
		Locations  []sarifLocation `json:"locations"`
		Properties map[string]any  `json:"properties,omitempty"`
	}
	sarifLocation struct {
		PhysicalLocation sarifPhysical `json:"physicalLocation"`
	}
	sarifPhysical struct {
		ArtifactLocation sarifArtifact `json:"artifactLocation"`
		Region           *sarifRegion  `json:"region,omitempty"`
	}
	sarifArtifact struct {
		URI string `json:"uri"`
	}
	sarifRegion struct {
		StartLine   int `json:"startLine"`
		StartColumn int `json:"startColumn,omitempty"`
	}
)

// sarifLevel maps a severity to a SARIF level. SARIF has no "info"; "note"
// is its lowest level that still shows up in GitHub code scanning.
func sarifLevel(s rules.Severity) string {
	switch s {
	case rules.SeverityError:
		return "error"
	case rules.SeverityWarning:
		return "warning"
	case rules.SeverityNone:
		return "none"
	}
	return "note"
}

// sarifURI turns a finding's file path into a SARIF artifact URI. Relative
// paths stay relative (GitHub resolves them against the repo root); absolute
// paths become file:// URIs.
func sarifURI(path string) string {
	p := filepath.ToSlash(path)
	if filepath.IsAbs(path) || strings.HasPrefix(p, "/") {
		if !strings.HasPrefix(p, "/") {
			p = "/" + p // Windows: C:/x -> /C:/x
		}
		return (&url.URL{Scheme: "file", Path: p}).String()
	}
	return (&url.URL{Path: strings.TrimPrefix(p, "./")}).String()
}

// sarifRules lists every rule, with ML000 (unparseable file) first, plus any
// rule a finding names that isn't registered. It returns the rule list and
// each rule's index in it.
func sarifRules(findings []rules.Finding) ([]sarifRule, map[string]int) {
	list := []sarifRule{{
		ID:                   lint.SyntaxRuleID,
		Name:                 lint.SyntaxRuleName,
		ShortDescription:     sarifMessage{"Workflow file could not be read or parsed, so it wasn't checked."},
		DefaultConfiguration: sarifRuleLevel{"error"},
	}}
	for _, r := range rules.All() {
		list = append(list, sarifRule{
			ID:                   r.ID(),
			Name:                 r.Name(),
			ShortDescription:     sarifMessage{r.Summary()},
			HelpURI:              ruleDocURI + r.ID() + "/",
			DefaultConfiguration: sarifRuleLevel{sarifLevel(r.DefaultSeverity())},
		})
	}
	index := make(map[string]int, len(list))
	for i, r := range list {
		index[r.ID] = i
	}
	for _, f := range findings {
		if _, ok := index[f.RuleID]; !ok {
			index[f.RuleID] = len(list)
			list = append(list, sarifRule{
				ID:                   f.RuleID,
				Name:                 f.RuleName,
				ShortDescription:     sarifMessage{f.RuleName},
				DefaultConfiguration: sarifRuleLevel{sarifLevel(f.Severity)},
			})
		}
	}
	return list, index
}

// SARIF writes a SARIF 2.1.0 log with one run, for upload to GitHub code
// scanning or any other SARIF viewer.
func SARIF(w io.Writer, res *lint.Result, version string) error {
	ruleList, index := sarifRules(res.Findings)
	results := make([]sarifResult, 0, len(res.Findings))
	for _, f := range res.Findings {
		text := f.Message
		if f.Why != "" {
			text += "\n\n" + f.Why
		}
		loc := sarifPhysical{ArtifactLocation: sarifArtifact{URI: sarifURI(f.File)}}
		if f.Line > 0 {
			loc.Region = &sarifRegion{StartLine: f.Line}
			if f.Col > 0 {
				loc.Region.StartColumn = f.Col
			}
		}
		r := sarifResult{
			RuleID:    f.RuleID,
			RuleIndex: index[f.RuleID],
			Level:     sarifLevel(f.Severity),
			Message:   sarifMessage{text},
			Locations: []sarifLocation{{PhysicalLocation: loc}},
		}
		if f.EstMinutesPerMonth != nil {
			r.Properties = map[string]any{"estMinutesPerMonth": *f.EstMinutesPerMonth}
		}
		results = append(results, r)
	}
	out := sarifLog{
		Schema:  sarifSchema,
		Version: sarifVersion,
		Runs: []sarifRun{{
			Tool: sarifTool{Driver: sarifDriver{
				Name:           "minutelint",
				Version:        version,
				InformationURI: infoURI,
				Rules:          ruleList,
			}},
			Results: results,
		}},
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
