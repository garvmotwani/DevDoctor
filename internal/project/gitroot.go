package project

// Git repository discovery, for a scan that starts below the repository root.
// The rest of DevDoctor is directory-scoped on purpose, but a repository is
// not: `apps/web` inside a checkout is still a tracked tree, and walking up is
// the same rule Git itself applies. Nothing here runs a Git command or reads
// any file content beyond ignore pattern lines.

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// gitRoot returns the nearest directory at or above dir that holds a .git
// entry, which is a directory in a normal checkout and a plain file in a
// worktree. The walk stops at the volume root, so it never looks further
// than the ancestors of the directory the user pointed at.
func gitRoot(dir string) (string, bool) {
	current := dir
	for {
		if _, err := os.Lstat(filepath.Join(current, ".git")); err == nil {
			return current, true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		current = parent
	}
}

// appendRules adds one ignore file's patterns to the rule list.
func appendRules(rules []IgnoreRule, patterns []string, prefix string) []IgnoreRule {
	for _, pattern := range patterns {
		rules = append(rules, IgnoreRule{Pattern: pattern, Prefix: prefix})
	}
	return rules
}

// inheritedIgnoreRules reads the ignore files that govern dir but live above
// it: the repository root's .git/info/exclude, then each .gitignore from that
// root down to dir's parent. They are returned in the order Git applies them,
// with the prefix each file has relative to the repository root.
//
// A file that cannot be read marks the whole answer incomplete instead of
// failing the scan: the project itself was scanned successfully, and a rule
// that would say "not ignored" must know that it never saw this file.
func inheritedIgnoreRules(root, dir string) ([]IgnoreRule, bool, error) {
	var rules []IgnoreRule

	// info/exclude belongs to the repository, so it is only read when .git
	// is the directory a normal checkout has.
	if info, err := os.Lstat(filepath.Join(root, ".git")); err == nil && info.IsDir() {
		patterns, ok, err := readIgnoreFile(os.DirFS(root), path.Join(".git", "info", "exclude"))
		if err != nil {
			return nil, true, nil
		}
		if ok {
			rules = appendRules(rules, patterns, "")
		}
	}

	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return nil, false, fmt.Errorf("locate %q inside %q: %w", dir, root, err)
	}

	// Every level between the repository root and dir may hold a .gitignore
	// that governs dir as well; dir's own file was already read by the scan.
	levels := []string{""}
	prefix := ""
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == "" || part == "." {
			continue
		}
		prefix = path.Join(prefix, part)
		levels = append(levels, prefix)
	}
	for _, level := range levels[:len(levels)-1] {
		patterns, ok, err := readIgnoreFile(os.DirFS(root), path.Join(level, ".gitignore"))
		if err != nil {
			return nil, true, nil
		}
		if ok {
			rules = appendRules(rules, patterns, level)
		}
	}
	return rules, false, nil
}
