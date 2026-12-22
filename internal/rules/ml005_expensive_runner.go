package rules

import (
	"regexp"
	"strings"

	"github.com/rhysd/actionlint"

	"github.com/kundan121/minutelint/internal/load"
)

type expensiveRunnerRule struct{ meta }

var expensiveRunner = &expensiveRunnerRule{meta{
	id:       "ML005",
	name:     "expensive-runner",
	severity: SeverityInfo,
	summary:  "macOS/Windows runner for steps that look platform-neutral",
	why: "GitHub bills macOS and Windows minutes at a higher rate than Linux. " +
		"If nothing in the job needs that OS, a Linux runner does the same work for less. " +
		"This is a heuristic: if you run there on purpose (e.g. to test on that OS), disable it inline.",
}}

// Things in run: scripts that only make sense on macOS or Windows.
var platformCommands = []string{
	// macOS
	"xcodebuild", "xcrun", "xcode-select", "brew ", "swift ", "pod install", "fastlane",
	"codesign", "notarytool", "hdiutil", "productbuild", "pkgbuild", "lipo ",
	"security find-identity", "security import", "security create-keychain",
	"security unlock-keychain", "security set-key-partition-list",
	// Windows
	"msbuild", "choco ", "winget", "signtool", "vcpkg", "devenv", "iscc", "wix", "candle.exe",
	"dumpbin", "certutil", "reg add", "reg query", ".exe", ".ps1", ".bat", ".cmd", "vsdevcmd",
	`c:\`, "$env:",
}

// Substrings in uses: that point at an OS-specific action.
var platformActions = []string{
	"xcode", "msbuild", "apple", "ios", "macos", "windows", "choco", "msvc", "visual-studio",
	"vsdevcmd", "codesign", "notariz", "swift", "cocoapods", "fastlane", "winget", "signtool",
	"setup-msys2", "cygwin", "wsl",
}

// Words in a job's ID or name that say "this job is about this OS".
var osWords = map[string]bool{
	"mac": true, "macos": true, "osx": true, "darwin": true, "ios": true, "ipados": true,
	"tvos": true, "watchos": true, "visionos": true, "xcode": true, "swift": true, "apple": true,
	"win": true, "windows": true, "msvc": true, "msi": true, "msys": true, "mingw": true,
	"cygwin": true, "uwp": true, "winui": true, "wpf": true,
}

var nonLetters = regexp.MustCompile(`[^a-z]+`)

func mentionsOS(s string) bool {
	for _, w := range nonLetters.Split(strings.ToLower(s), -1) {
		if osWords[w] {
			return true
		}
	}
	return false
}

func osOnlyShell(s *actionlint.String) bool {
	if s == nil {
		return false
	}
	v := strings.ToLower(strings.TrimSpace(s.Value))
	// pwsh runs everywhere; Windows PowerShell and cmd don't.
	return v == "powershell" || v == "cmd" || strings.HasPrefix(v, "powershell ") || strings.HasPrefix(v, "cmd ")
}

func defaultsShell(d *actionlint.Defaults) *actionlint.String {
	if d == nil || d.Run == nil {
		return nil
	}
	return d.Run.Shell
}

// looksPlatformSpecific reports whether anything in the job needs its OS.
func looksPlatformSpecific(w *actionlint.Workflow, j *actionlint.Job) bool {
	if mentionsOS(j.ID.Value) || (j.Name != nil && mentionsOS(j.Name.Value)) {
		return true
	}
	if osOnlyShell(defaultsShell(w.Defaults)) || osOnlyShell(defaultsShell(j.Defaults)) {
		return true
	}
	for _, s := range j.Steps {
		if s.If != nil && strings.Contains(s.If.Value, "runner.os") {
			return true
		}
		switch e := s.Exec.(type) {
		case *actionlint.ExecRun:
			if osOnlyShell(e.Shell) {
				return true
			}
			if e.Run != nil {
				run := strings.ToLower(e.Run.Value) + " "
				for _, c := range platformCommands {
					if strings.Contains(run, c) {
						return true
					}
				}
			}
		case *actionlint.ExecAction:
			if e.Uses == nil {
				continue
			}
			uses := strings.ToLower(e.Uses.Value)
			for _, a := range platformActions {
				if strings.Contains(uses, a) {
					return true
				}
			}
		}
	}
	return false
}

// paidLabel returns the first macOS/Windows hosted-runner label, or nil.
func paidLabel(r *actionlint.Runner) *actionlint.String {
	if r == nil || r.LabelsExpr != nil {
		// runs-on: ${{ matrix.os }} and friends are a deliberate choice.
		return nil
	}
	var found *actionlint.String
	for _, l := range r.Labels {
		v := strings.ToLower(l.Value)
		if v == "self-hosted" {
			return nil // not billed per minute by GitHub
		}
		if found == nil && (strings.HasPrefix(v, "macos-") || strings.HasPrefix(v, "windows-")) {
			found = l
		}
	}
	return found
}

func (r *expensiveRunnerRule) Check(f *load.File, _ Settings) []Finding {
	var out []Finding
	for _, j := range jobs(f.Workflow) {
		label := paidLabel(j.RunsOn)
		if label == nil || looksPlatformSpecific(f.Workflow, j) || f.HasParallelSteps(j.ID.Value) {
			continue
		}
		osName := "Windows"
		if strings.HasPrefix(strings.ToLower(label.Value), "macos-") {
			osName = "macOS"
		}
		out = append(out, r.at(f, label.Pos,
			"job %q runs on %s but none of its steps look %s-specific; a Linux runner costs less per minute",
			j.ID.Value, label.Value, osName))
	}
	return out
}
