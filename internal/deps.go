package internal

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"
)

// DepResult holds the dependency count and the manifest it was read from.
type DepResult struct {
	Count int
	From  string
}

// DepManifests are the manifests CountDeps understands, in probe order.
var DepManifests = []string{"go.mod", "pyproject.toml", "requirements.txt"}

// CountDeps counts third-party dependencies declared in the repo's manifest.
// Returns nil when no supported manifest is found. Callers must treat nil as
// "cannot enforce" — never as "zero dependencies".
func CountDeps(c *Contract, root string) *DepResult {
	candidates := DepManifests
	if c.DepsFrom != "" {
		candidates = []string{c.DepsFrom}
	}
	for _, name := range candidates {
		path := filepath.Join(root, name)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		switch {
		case strings.HasSuffix(name, "go.mod"):
			if r := parseGoMod(path, name); r != nil {
				return r
			}
		case strings.HasSuffix(name, "pyproject.toml"):
			if r := parsePyproject(path, name); r != nil {
				return r
			}
		case strings.HasSuffix(name, "requirements.txt"):
			if r := parseRequirements(path, name); r != nil {
				return r
			}
		}
	}
	return nil
}

// parseGoMod counts direct requires in a go.mod. Requires marked "// indirect"
// are transitive — pulled in by a direct dep, not chosen — and do not count
// against the ceiling. Handles both the single-line and parenthesised forms,
// with whatever spacing Go itself accepts: `require(` opens a block too.
func parseGoMod(path, name string) *DepResult {
	n := 0
	inBlock := false
	err := eachLine(path, func(_ int, line string) {
		line, comment, _ := strings.Cut(line, "//")
		line = strings.TrimSpace(line)
		rest, isRequire := strings.CutPrefix(line, "require")
		switch {
		case line == "":
		case inBlock && line == ")":
			inBlock = false
		case isRequire && !inBlock && strings.TrimSpace(rest) == "(":
			inBlock = true
		case inBlock || isRequire && strings.TrimSpace(rest) != rest:
			if !indirect.MatchString(comment) {
				n++
			}
		}
	})
	if err != nil {
		return nil
	}
	return &DepResult{Count: n, From: name}
}

// indirect matches the comment by which Go marks a transitive require.
var indirect = regexp.MustCompile(`^\s*indirect\s*(;|$)`)

type pyproject struct {
	Project struct {
		Dependencies []string `toml:"dependencies"`
	} `toml:"project"`
}

func parsePyproject(path, name string) *DepResult {
	var p pyproject
	if _, err := toml.DecodeFile(path, &p); err != nil {
		return nil
	}
	return &DepResult{Count: len(p.Project.Dependencies), From: name}
}

func parseRequirements(path, name string) *DepResult {
	n := 0
	err := eachLine(path, func(_ int, line string) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			n++
		}
	})
	if err != nil {
		return nil
	}
	return &DepResult{Count: n, From: name}
}
