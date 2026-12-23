package internal

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// walkSkip is the set of directory names ignored during the fallback walk.
var walkSkip = map[string]bool{
	".git": true, "__pycache__": true, ".venv": true, "venv": true,
	"node_modules": true, ".mypy_cache": true, ".pytest_cache": true,
	".ruff_cache": true, "dist": true, "build": true, "target": true,
	".idea": true, ".tox": true,
}

// TrackedFiles returns the list of files to check. It prefers git ls-files
// (which honours .gitignore) and falls back to a filtered directory walk
// when git is unavailable or the directory is not a repository.
func TrackedFiles(root string) ([]string, error) {
	if files, err := gitLsFiles(root); err == nil && len(files) > 0 {
		return files, nil
	}
	return walkFiles(root)
}

func gitLsFiles(root string) ([]string, error) {
	// -z: names are separated by NUL and never quoted. Without it git prints
	// "caf\303\251.py", quotes included, and the file matches nothing.
	cmd := exec.Command("git", "-C", root, "ls-files", "-z")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, name := range strings.Split(string(out), "\x00") {
		if name != "" {
			files = append(files, filepath.Join(root, filepath.FromSlash(name)))
		}
	}
	return files, nil
}

func walkFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err // an unreadable directory may hide anything
		}
		if d.IsDir() {
			if walkSkip[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		files = append(files, path)
		return nil
	})
	return files, err
}

// eachLine calls fn with each line of a file and its number, from 1. Lines can
// be any length: bufio.Scanner stops for good at the first one over 64 KB. A
// directory (a submodule, say) has no lines. An error means that the file was
// not read to the end, and callers must not treat that as a pass.
func eachLine(path string, fn func(n int, line string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.IsDir() {
		return nil
	}
	r := bufio.NewReader(f)
	for n := 1; ; n++ {
		line, err := r.ReadString('\n')
		if err != nil && err != io.EOF {
			return err
		}
		if line == "" {
			return nil
		}
		fn(n, strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"))
	}
}

// CountLines returns the number of lines in a file.
func CountLines(path string) (int, error) {
	n := 0
	err := eachLine(path, func(int, string) { n++ })
	return n, err
}

// HasExt reports whether path has one of the given extensions.
func HasExt(path string, exts []string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	for _, e := range exts {
		if ext == e {
			return true
		}
	}
	return false
}

// RelPosix returns the POSIX-style relative path of abs with respect to root.
func RelPosix(root, abs string) string {
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		return abs
	}
	return filepath.ToSlash(rel)
}
