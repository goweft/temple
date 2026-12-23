package internal

import (
	"fmt"
	"regexp"
	"strings"
)

// Finding is a single scope violation.
type Finding struct {
	Check    string // structure | files | lines | deps | forbid
	Message  string
	Path     string // relative POSIX path, empty for repo-level findings
	Line     int    // 0 = no specific line
	Severity string // "error" | "warning"
}

// Stats holds the measured values for the three budgets.
type Stats struct {
	Files int
	Lines int
	Deps  *int // nil when no manifest found
}

// Run executes all five checks and returns findings + stats.
func Run(root string, c *Contract) ([]Finding, Stats, error) {
	files, err := TrackedFiles(root)
	if err != nil {
		return nil, Stats{}, fmt.Errorf("temple: file discovery failed: %w", err)
	}

	var findings []Finding
	findings = append(findings, checkStructure(c, root, files)...)
	lines, unread := countSource(c, root, files)
	findings = append(findings, checkCounts(c, len(files), lines, unread)...)
	findings = append(findings, checkDeps(c, root)...)
	findings = append(findings, checkForbid(c, root, files)...)

	stats := Stats{Files: len(files), Lines: lines}
	if dr := CountDeps(c, root); dr != nil {
		n := dr.Count
		stats.Deps = &n
	}

	return findings, stats, nil
}

func newFinding(check, msg, path string, line int) Finding {
	return Finding{Check: check, Message: msg, Path: path, Line: line, Severity: "error"}
}

// checkStructure — every tracked file must match an allow glob.
func checkStructure(c *Contract, root string, files []string) []Finding {
	if len(c.Allow) == 0 {
		return nil
	}
	var out []Finding
	for _, f := range files {
		rel := RelPosix(root, f)
		if !matchesAny(rel, c.Allow) {
			out = append(out, newFinding("structure", "file outside declared scope", rel, 0))
		}
	}
	return out
}

// unreadable is the finding for a file that a check could not read to the end.
func unreadable(check, rel string) Finding {
	return newFinding(check, "file could not be read, so it was not checked", rel, 0)
}

// countSource counts the lines of the source files, and lists those that could
// not be read to the end.
func countSource(c *Contract, root string, files []string) (lines int, unread []string) {
	for _, f := range files {
		if HasExt(f, c.CountExt) {
			n, err := CountLines(f)
			lines += n
			if err != nil {
				unread = append(unread, RelPosix(root, f))
			}
		}
	}
	return lines, unread
}

// checkCounts — file count and source line budget. Fails closed: a file that
// could not be counted is a finding, not zero lines.
func checkCounts(c *Contract, files, lines int, unread []string) []Finding {
	var out []Finding
	if c.MaxFiles != nil && files > *c.MaxFiles {
		out = append(out, newFinding("files",
			fmt.Sprintf("tracked file count %d exceeds ceiling %d", files, *c.MaxFiles),
			"", 0))
	}
	if c.MaxLines != nil {
		for _, rel := range unread {
			out = append(out, unreadable("lines", rel))
		}
		if lines > *c.MaxLines {
			out = append(out, newFinding("lines",
				fmt.Sprintf("source line count %d exceeds budget %d", lines, *c.MaxLines),
				"", 0))
		}
	}
	return out
}

// checkDeps — third-party dependency ceiling. Fails closed: a declared ceiling
// with no parseable manifest is a finding, not a silent pass. A check that could
// not run is not a check that passed.
func checkDeps(c *Contract, root string) []Finding {
	if c.MaxDeps == nil {
		return nil
	}
	dr := CountDeps(c, root)
	if dr == nil {
		looked := strings.Join(DepManifests, ", ")
		if c.DepsFrom != "" {
			looked = c.DepsFrom
		}
		return []Finding{newFinding("deps",
			fmt.Sprintf("max_deps is declared but no dependency manifest could be parsed (looked for: %s)", looked),
			"", 0)}
	}
	if dr.Count > *c.MaxDeps {
		return []Finding{newFinding("deps",
			fmt.Sprintf("%d third-party dependencies in %s exceeds ceiling %d",
				dr.Count, dr.From, *c.MaxDeps),
			"", 0)}
	}
	return nil
}

// checkForbid — no forbidden pattern may appear in source files. Fails closed:
// a file that could not be searched is a finding.
func checkForbid(c *Contract, root string, files []string) []Finding {
	if len(c.Forbid) == 0 {
		return nil
	}
	compiled := make([]*regexp.Regexp, len(c.Forbid))
	for i, raw := range c.Forbid {
		compiled[i] = regexp.MustCompile(raw)
	}

	var out []Finding
	for _, f := range files {
		if !HasExt(f, c.CountExt) {
			continue
		}
		rel := RelPosix(root, f)
		err := eachLine(f, func(lineno int, line string) {
			for i, rx := range compiled {
				if rx.MatchString(line) {
					out = append(out, newFinding("forbid",
						fmt.Sprintf("forbidden pattern /%s/", c.Forbid[i]),
						rel, lineno))
				}
			}
		})
		if err != nil {
			out = append(out, unreadable("forbid", rel))
		}
	}
	return out
}
