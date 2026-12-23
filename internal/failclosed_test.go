package internal_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goweft/temple/internal"
)

// Every test here is a repo that breaks its own contract and used to pass,
// because a check stopped early or never ran. A check that could not run is
// not a check that passed.

const strictContract = `
[scope]
purpose   = "fail-closed fixture"
allow     = ["**"]
max_lines = 5
forbid    = ["NETCALL_FORBIDDEN"]
`

// longLine is past the 64 KB at which bufio.Scanner gives up.
var longLine = "x = '" + strings.Repeat("a", 70_000) + "'\n"

func TestLongLineDoesNotEndTheScan(t *testing.T) {
	body := longLine + strings.Repeat("y = 1\n", 10) + "NETCALL_FORBIDDEN\n"
	findings, stats := runTestWith(t, map[string]string{"a.py": body}, strictContract)
	if stats.Lines != 12 {
		t.Errorf("expected 12 lines, got %d", stats.Lines)
	}
	if !hasCheck(findings, "lines") {
		t.Error("expected lines finding")
	}
	for _, f := range findings {
		if f.Check == "forbid" && f.Line == 12 {
			return
		}
	}
	t.Errorf("expected forbid finding at line 12, got %v", findings)
}

func TestLineCountUnchangedForOrdinaryFiles(t *testing.T) {
	for body, want := range map[string]int{"": 0, "a": 1, "a\n": 1, "a\nb": 2, "a\r\nb\r\n": 2, "\n\n": 2} {
		_, stats := runTestWith(t, map[string]string{"a.py": body}, strictContract)
		if stats.Lines != want {
			t.Errorf("%q: expected %d lines, got %d", body, want, stats.Lines)
		}
	}
}

func TestMisspelledKeyIsAnError(t *testing.T) {
	for _, contract := range []string{
		"[scope]\npurpose = \"x\"\nmax_line = 5\n",
		"max_files = 5\n[scope]\npurpose = \"x\"\n",
	} {
		_, cfg := setup(t, nil, contract)
		_, err := internal.LoadContract(cfg)
		if err == nil || !strings.Contains(err.Error(), "max_") {
			t.Errorf("expected an error naming the key, got %v", err)
		}
	}
}

func TestMissingScopeTableIsAnError(t *testing.T) {
	for _, contract := range []string{"", "purpose = \"x\"\nmax_lines = 5\n"} {
		_, cfg := setup(t, nil, contract)
		if _, err := internal.LoadContract(cfg); err == nil || !strings.Contains(err.Error(), "[scope]") {
			t.Errorf("%q: expected an error about [scope], got %v", contract, err)
		}
	}
}

func TestUnreadableFileIsAFinding(t *testing.T) {
	root, cfg := setup(t, map[string]string{"a.py": "x = 1\n"}, strictContract)
	// A link to nowhere: listed, but it cannot be read, even by root.
	if err := os.Symlink("nowhere", filepath.Join(root, "gone.py")); err != nil {
		t.Skip("no symlinks here")
	}
	c, err := internal.LoadContract(cfg)
	if err != nil {
		t.Fatal(err)
	}
	findings, _, err := internal.Run(root, c)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []string{"lines", "forbid"} {
		found := false
		for _, f := range findings {
			found = found || (f.Check == check && f.Path == "gone.py")
		}
		if !found {
			t.Errorf("expected a %s finding for gone.py, got %v", check, findings)
		}
	}
}

func gitRepo(t *testing.T, files map[string]string, contract string) []internal.Finding {
	t.Helper()
	root, cfg := setup(t, files, contract)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Skipf("git: %v %s", err, out)
		}
	}
	c, err := internal.LoadContract(cfg)
	if err != nil {
		t.Fatal(err)
	}
	findings, _, err := internal.Run(root, c)
	if err != nil {
		t.Fatal(err)
	}
	return findings
}

// git quotes such names unless it is told not to, so they matched nothing.
func TestAccentedNamesAreScannedAndMatched(t *testing.T) {
	contract := strings.Replace(strictContract, `["**"]`, `["café/*.py", "*.toml"]`, 1)
	findings := gitRepo(t, map[string]string{"café/né.py": "NETCALL_FORBIDDEN\n"}, contract)
	if len(findings) != 1 || findings[0].Check != "forbid" || findings[0].Path != "café/né.py" {
		t.Errorf("expected one forbid finding for café/né.py, got %v", findings)
	}
}

func TestGoModRequireSpellings(t *testing.T) {
	for gomod, want := range map[string]int{
		"module m\nrequire(\n\ta.com/b v1.0.0\n)\n":                         1,
		"module m\nrequire\t(\n\ta.com/b v1.0.0\n)\n":                       1,
		"module m\nrequire ( // no indirect ones\n\ta.com/b v1.0.0\n)\n":    1,
		"module m\nrequire\ta.com/b v1.0.0\n":                               1,
		"module m\nrequire a.com/b v1.0.0 // indirect\n":                    0,
		"module m\nrequire (\n\ta.com/b v1.0.0 //indirect; old\n)\n":        0,
		"module m\nreplace (\n\ta.com/b => ../b\n)\nexclude a.com/c v1.0.0": 0,
	} {
		dr := countDeps(t, map[string]string{"go.mod": gomod})
		if dr == nil || dr.Count != want {
			t.Errorf("%q: expected %d, got %v", gomod, want, dr)
		}
	}
}

func TestLongLineInRequirements(t *testing.T) {
	dr := countDeps(t, map[string]string{"requirements.txt": "# " + longLine + "a\nb\n"})
	if dr == nil || dr.Count != 2 {
		t.Errorf("expected 2, got %v", dr)
	}
}
