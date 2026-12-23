package target

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultIgnoredDirs are git and common build/dependency directories skipped
// by ScanWorkspaceFiles unless overridden.
var DefaultIgnoredDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"target":       true,
	"vendor":       true,
	".next":        true,
	".cache":       true,
	"__pycache__":  true,
	"bin":          true,
	"obj":          true,
}

// WorkspaceFile represents a file or directory in the workspace.
type WorkspaceFile struct {
	Path  string `json:"path"`
	IsDir bool   `json:"is_dir"`
}

// ScanWorkspaceFiles walks rootDir and returns relative file and directory paths,
// skipping hidden/git/build directories and .gitignore patterns (capped for speed).
func ScanWorkspaceFiles(rootDir string, ignoreDirs map[string]bool) []WorkspaceFile {
	if ignoreDirs == nil {
		ignoreDirs = DefaultIgnoredDirs
	}
	gitIgnore := loadGitIgnore(rootDir)
	const maxEntries = 1000
	const maxDepth = 5
	var out []WorkspaceFile
	_ = filepath.WalkDir(rootDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || path == rootDir {
			return nil
		}
		if len(out) >= maxEntries {
			return filepath.SkipAll
		}
		name := d.Name()
		rel, rerr := filepath.Rel(rootDir, path)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(name, ".") || ignoreDirs[name] || matchesGitIgnore(rel, name, true, gitIgnore) {
				return filepath.SkipDir
			}
			if strings.Count(rel, "/") >= maxDepth {
				out = append(out, WorkspaceFile{Path: rel + "/", IsDir: true})
				return filepath.SkipDir
			}
			out = append(out, WorkspaceFile{Path: rel + "/", IsDir: true})
			return nil
		}
		if strings.HasPrefix(name, ".") || matchesGitIgnore(rel, name, false, gitIgnore) {
			return nil
		}
		out = append(out, WorkspaceFile{Path: rel, IsDir: false})
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out
}

func loadGitIgnore(rootDir string) []string {
	data, err := os.ReadFile(filepath.Join(rootDir, ".gitignore"))
	if err != nil {
		return nil
	}
	var pats []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		pats = append(pats, strings.TrimSuffix(line, "/"))
	}
	return pats
}

func matchesGitIgnore(rel, base string, isDir bool, pats []string) bool {
	for _, p := range pats {
		if p == base || p == rel {
			return true
		}
		if matched, _ := filepath.Match(p, base); matched {
			return true
		}
		if isDir && strings.HasPrefix(rel, p+"/") {
			return true
		}
	}
	return false
}
