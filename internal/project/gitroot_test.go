package project

import (
	"os"
	"path/filepath"
	"testing"
)

// writeRepoFile creates a file and the directories above it.
func writeRepoFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", name, err)
	}
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q): %v", name, err)
	}
}

func TestGitRootFindsRepositoryAbove(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, filepath.Join(repo, ".git", "config"), "[core]\n")
	app := filepath.Join(repo, "apps", "web")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	root, ok := gitRoot(app)
	if !ok {
		t.Fatal("gitRoot found no repository above the directory")
	}
	if filepath.Clean(root) != filepath.Clean(repo) {
		t.Errorf("gitRoot = %q, want %q", root, repo)
	}
}

// TestScanPathInsideRepository covers the false positive that a subdirectory
// used to produce: a tracked tree was reported as no repository at all, and
// the ignore files above it were never read.
func TestScanPathInsideRepository(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, filepath.Join(repo, ".git", "config"), "[core]\n")
	writeRepoFile(t, filepath.Join(repo, ".gitignore"), "node_modules\n*.log\n")
	app := filepath.Join(repo, "apps", "web")
	writeRepoFile(t, filepath.Join(app, "package.json"), "{\"name\":\"web\"}\n")
	writeRepoFile(t, filepath.Join(app, ".env.local"), "API_URL=x\n")

	rep, err := ScanPath(app)
	if err != nil {
		t.Fatalf("ScanPath: %v", err)
	}
	if !rep.Present[".git"] {
		t.Error("a parent .git must count as a repository")
	}
	if rep.RepoPrefix != "apps/web" {
		t.Errorf("RepoPrefix = %q, want apps/web", rep.RepoPrefix)
	}
	if !rep.Ignores("node_modules") {
		t.Error("the repository root .gitignore should cover node_modules")
	}
	if rep.Ignores(".env.local") {
		t.Error("a pattern that does not list .env.local must not claim it is ignored")
	}
}

// TestScanPathAnchoredPatterns covers the two shapes a pattern above the
// scanned directory can take: one anchored at the repository root, and one
// that matches a name at any depth.
func TestScanPathAnchoredPatterns(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, filepath.Join(repo, ".git", "config"), "[core]\n")
	writeRepoFile(t, filepath.Join(repo, ".gitignore"), "apps/web/*.local\n.env\n")
	app := filepath.Join(repo, "apps", "web")
	writeRepoFile(t, filepath.Join(app, ".env.local"), "API_URL=x\n")
	writeRepoFile(t, filepath.Join(app, ".env"), "A=b\n")

	rep, err := ScanPath(app)
	if err != nil {
		t.Fatalf("ScanPath: %v", err)
	}
	if !rep.Ignores(".env.local") {
		t.Error("an anchored pattern should cover apps/web/.env.local")
	}
	if !rep.Ignores(".env") {
		t.Error("a pattern without a separator should cover a nested .env")
	}
}

// TestScanPathPatternOutsideDirectory keeps a nearby pattern from hiding a
// file it does not govern: apps/api/.env.local says nothing about apps/web.
func TestScanPathPatternOutsideDirectory(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, filepath.Join(repo, ".git", "config"), "[core]\n")
	writeRepoFile(t, filepath.Join(repo, ".gitignore"), "apps/api/.env.local\n")
	app := filepath.Join(repo, "apps", "web")
	writeRepoFile(t, filepath.Join(app, "package.json"), "{\"name\":\"web\"}\n")
	writeRepoFile(t, filepath.Join(app, ".env.local"), "API_URL=x\n")

	rep, err := ScanPath(app)
	if err != nil {
		t.Fatalf("ScanPath: %v", err)
	}
	if rep.Ignores(".env.local") {
		t.Error("a pattern for another directory must not claim this file is ignored")
	}
}

// TestScanPathAtRepositoryRoot keeps the earlier behaviour: scanning the root
// itself sets no prefix and still reads its own ignore files.
func TestScanPathAtRepositoryRoot(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, filepath.Join(repo, ".git", "config"), "[core]\n")
	writeRepoFile(t, filepath.Join(repo, ".gitignore"), ".env\n")
	writeRepoFile(t, filepath.Join(repo, "package.json"), "{\"name\":\"root\"}\n")
	writeRepoFile(t, filepath.Join(repo, ".env"), "A=b\n")

	rep, err := ScanPath(repo)
	if err != nil {
		t.Fatalf("ScanPath: %v", err)
	}
	if rep.RepoPrefix != "" {
		t.Errorf("RepoPrefix = %q, want empty at the repository root", rep.RepoPrefix)
	}
	if !rep.Ignores(".env") {
		t.Error("the root .gitignore should cover the root .env")
	}
}
