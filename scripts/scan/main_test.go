package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepoID(t *testing.T) {
	if got := repoID("repos/0007/.github/workflows/ci.yml"); got != "0007" {
		t.Errorf("repoID = %q", got)
	}
}

func TestKeySplitsML008(t *testing.T) {
	if got := key(Finding{RuleID: "ML008", Severity: "info"}); got != "ML008-fork-guard" {
		t.Errorf("key = %q", got)
	}
	if got := key(Finding{RuleID: "ML008", Severity: "warning"}); got != "ML008" {
		t.Errorf("key = %q", got)
	}
}

func TestPickOnePerRepo(t *testing.T) {
	all := []Finding{
		{RuleID: "ML001", File: "repos/0001/.github/workflows/a.yml"},
		{RuleID: "ML001", File: "repos/0001/.github/workflows/b.yml"},
		{RuleID: "ML001", File: "repos/0002/.github/workflows/a.yml"},
		{RuleID: "ML002", File: "repos/0003/.github/workflows/a.yml"},
	}
	got := pick(all, "ML001", 30, 1)
	if len(got) != 2 || repoID(got[0].File) == repoID(got[1].File) {
		t.Errorf("pick = %v", got)
	}
}

func TestCheckEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := checkEmpty(dir); err != nil {
		t.Errorf("empty dir refused: %v", err)
	}
	// A run that failed half way leaves repos/ but no repos.json.
	if err := os.Mkdir(filepath.Join(dir, "repos"), 0o750); err != nil {
		t.Fatal(err)
	}
	if checkEmpty(dir) == nil {
		t.Error("half a scan accepted")
	}
}
