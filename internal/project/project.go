// Package project inspects the directory DevDoctor was run from and
// reports what kind of project it looks like.
//
// Detection is deliberately conservative: marker files establish project
// types, and the small set of manifests we parse produces facts only from
// explicit, well-known metadata. For example, a React claim requires React
// to appear in package.json dependencies.
//
// All filesystem access goes through the fs.FS interface (os.DirFS for
// the real disk, fstest.MapFS in tests) so detection logic is testable
// without touching the user's disk. Inside an fs.FS, paths are always
// slash-separated, even on Windows — which is why this file uses
// path.Join, never filepath.Join, for paths *inside* the FS.
package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/garvmotwani/DevDoctor/internal/env"
)

// Fact is one thing we believe about the project, with optional detail.
type Fact struct {
	Label  string // short claim, e.g. "Node.js project"
	Detail string // optional extra information
}

// SuppressionFile is the project file that lists rule IDs DevDoctor should
// leave out. It is read from the project root only, and only IDs are kept.
const SuppressionFile = ".devdoctorignore"

// Report is the result of scanning one project directory.
//
// Facts are for humans; Present, Env and EnvExample are for rules.
// Rules ask about raw paths ("does package.json exist?") instead of
// matching on display labels, so rewording a Fact can never silently
// break a rule.
type Report struct {
	Root       string          // the directory that was scanned
	Facts      []Fact          // every claim made about the project
	Present    map[string]bool // marker paths (slash-separated, relative to Root) that exist
	Env        *env.File       // parsed .env; nil when the file does not exist
	EnvExample *env.File       // parsed example env file; nil when none exists

	// EnvExampleFile is the name of the example env file that was read, so a
	// diagnostic can say ".env.sample" when that is what the project ships
	// instead of assuming ".env.example".
	EnvExampleFile string
	Package        *PackageManifest // parsed package.json; nil when absent or invalid
	PackageErr     bool             // package.json exists but is not valid JSON

	// NodeVersion is the installed Node.js version observed by the tool
	// check, e.g. "20.11.0"; "" when Node is absent or its version was
	// not understood. It lives in the report so rules can compare it
	// with package.json without running a command or re-parsing output.
	NodeVersion string

	// GoVersion is the installed Go version observed by the tool check,
	// e.g. "1.27.0"; "" when Go is absent or its version was not read.
	// It is carried here for the same reason as NodeVersion: rules
	// compare it with go.mod without executing anything themselves.
	GoVersion string

	// GoModule is the safe subset of go.mod; nil when the file is absent.
	GoModule *GoModule

	// GoFiles counts top-level .go files, which is the evidence for the
	// "Go sources without a module" rule. Only names are read, never
	// file contents.
	GoFiles int

	// KeyFiles lists top-level entries whose name looks like private key
	// material. Only file names are kept: a key's contents are never read,
	// so nothing from one can reach a report.
	KeyFiles []string

	// Suppressed lists the rule IDs this project asked DevDoctor to leave out,
	// from .devdoctorignore at the project root. Only IDs are kept: any reason
	// written beside one stays in the file and is never stored or printed.
	Suppressed []string

	// PythonDependencies lists package *names* declared by requirements.txt,
	// pyproject.toml or Pipfile, normalized and sorted. Versions, extras,
	// markers and URLs are discarded: no rule reads them, and keeping them
	// would only widen what a report can carry.
	PythonDependencies []string

	// RepoPrefix is the slash-separated path from the Git repository root
	// to the scanned directory. It is "" when the scanned directory is the
	// repository root itself, and also when no repository was found. No rule
	// reads it: Ignores uses it to ask the question relative to the ignore
	// files that actually govern the path.
	RepoPrefix string

	// IgnoreRules is every pattern from the project's Git ignore files, in
	// the order Git applies them: the repository root's info/exclude first,
	// then each .gitignore from that root down to the scanned directory.
	// Only pattern lines are kept, and they are never printed: the question
	// a rule asks is "is this path ignored?", not "what is in .gitignore".
	IgnoreRules []IgnoreRule

	// IgnoreIncomplete is true when an ignore file exists but could not be
	// read. A rule must then stay silent rather than claim a path is
	// unignored, because that claim would rest on a file it never saw.
	IgnoreIncomplete bool

	// DockerIgnore is every pattern from the project root's .dockerignore, in
	// file order. Like the Git ignore rules it holds pattern lines only; the
	// question a rule asks is whether a file is kept out of the build context.
	DockerIgnore []string
}

// IgnoreRule is one pattern and the ignore file that declared it. Prefix is
// that file's directory relative to the repository root, so it is "" for the
// root's own .gitignore and .git/info/exclude.
type IgnoreRule struct {
	Pattern string
	Prefix  string
}

// Ignores reports whether the project's Git ignore files ignore name, a path
// relative to the scanned directory. Only the pattern shapes needed to answer
// that question are evaluated. Anything not understood is treated as "does not
// ignore", and a negation that matches is honoured, so a later `!.env` always
// cancels an earlier `.env`.
func (r Report) Ignores(name string) bool {
	return r.ignores(name, false)
}

// IgnoresDir is Ignores for a directory. Git's directory-only patterns
// (`node_modules/`) match a directory and nothing else, so a rule asking about
// a directory must say so or it would call a properly ignored directory
// unignored.
func (r Report) IgnoresDir(name string) bool {
	return r.ignores(name, true)
}

// DockerIgnores reports whether the project root's .dockerignore keeps name out
// of a Docker build context. Docker's pattern language matches Git's for the
// shapes this tool evaluates, and a `!` exception cancels an earlier match, so
// the same matcher is used. A pattern it cannot interpret counts as not
// excluding: calling a file filtered without evidence is the error that matters
// here.
func (r Report) DockerIgnores(name string) bool {
	ignored := false
	for _, rule := range r.DockerIgnore {
		negate := strings.HasPrefix(rule, "!")
		pattern := strings.TrimPrefix(rule, "!")
		if matchesIgnore(pattern, name, false) {
			ignored = !negate
		}
	}
	return ignored
}

// ignores is the shared implementation of Ignores and IgnoresDir.
func (r Report) ignores(name string, isDir bool) bool {
	full := name
	if r.RepoPrefix != "" {
		full = r.RepoPrefix + "/" + name
	}
	ignored := false
	for _, rule := range r.IgnoreRules {
		rel, applies := underPrefix(rule.Prefix, full)
		if !applies {
			continue
		}
		negate := strings.HasPrefix(rule.Pattern, "!")
		pattern := strings.TrimPrefix(rule.Pattern, "!")
		if matchesIgnore(pattern, rel, isDir) {
			ignored = !negate
		}
	}
	return ignored
}

// underPrefix returns full relative to prefix, and whether full is below
// prefix at all. An ignore file only governs paths under its own directory:
// a pattern from somewhere else cannot match, and applying it anyway would
// hide a file Git would still publish.
func underPrefix(prefix, full string) (string, bool) {
	if prefix == "" {
		return full, true
	}
	rel, ok := strings.CutPrefix(full, prefix+"/")
	return rel, ok
}

// matchesIgnore evaluates one Git ignore pattern against a path relative to
// the ignore file's own directory. A pattern without a separator matches a
// name at any depth, `**/` matches at any depth explicitly, and a pattern
// with a separator is anchored where its ignore file lives. A trailing
// separator makes the pattern directory-only, so it never matches a file; a
// malformed pattern matches nothing, because a guess is worse than no opinion.
func matchesIgnore(pattern, rel string, isDir bool) bool {
	dirOnly := strings.HasSuffix(pattern, "/")
	pattern = strings.TrimSuffix(pattern, "/")
	if pattern == "" || (dirOnly && !isDir) {
		return false
	}
	anyDepth := strings.HasPrefix(pattern, "**/")
	switch {
	case anyDepth:
		pattern = strings.TrimPrefix(pattern, "**/")
	case strings.HasPrefix(pattern, "/"):
		pattern = strings.TrimPrefix(pattern, "/")
	case !strings.Contains(pattern, "/"):
		// No separator: the pattern matches a name at any depth.
		return matchPattern(pattern, rel[strings.LastIndexByte(rel, '/')+1:])
	}
	if pattern == "" {
		return false
	}
	if anyDepth {
		return matchAtAnyDepth(pattern, rel)
	}
	return matchPattern(pattern, rel)
}

// matchPattern is path.Match with a malformed pattern treated as no match: a
// pattern this tool cannot read must never become a claim about a path.
func matchPattern(pattern, rel string) bool {
	matched, err := path.Match(pattern, rel)
	return err == nil && matched
}

// matchAtAnyDepth matches pattern against rel and against every path below
// one of its leading directories, which is what a `**/` prefix means in Git.
func matchAtAnyDepth(pattern, rel string) bool {
	if matchPattern(pattern, rel) {
		return true
	}
	for i := 0; i < len(rel); i++ {
		if rel[i] == '/' && matchPattern(pattern, rel[i+1:]) {
			return true
		}
	}
	return false
}

// GoModule is the small part of go.mod worth keeping: the module path, the
// language version directive, and whether any dependency is required at all.
// The requirements themselves, replace directives and checksums are excluded —
// they are large, and the only question a rule asks about them is whether they
// exist.
type GoModule struct {
	Module   string // module directive, e.g. "github.com/you/project"
	Version  string // go directive, e.g. "1.22"
	Requires bool   // at least one require directive names a module
}

// PackageManifest is the safe subset of package.json that DevDoctor needs for
// diagnostics. It deliberately excludes package scripts' command bodies,
// repository URLs, author fields and arbitrary config, which are irrelevant to
// diagnosis and would needlessly enlarge the report surface.
type PackageManifest struct {
	NodeEngine     string
	PackageManager string
	Frameworks     []string
	Dependencies   []string // dependency *names* only, sorted; versions are never kept
	Scripts        []string // script *names* only, sorted; commands are never kept
}

// commonScripts is the fixed set of entry points people and tools expect:
// "npm run dev", "npm start", "npm run build", "npm test".
var commonScripts = []string{"dev", "start", "build", "test"}

// HasScript reports whether package.json declares a script with that name.
// A nil manifest declares nothing, so callers need no nil check.
func (m *PackageManifest) HasScript(name string) bool {
	if m == nil {
		return false
	}
	for _, s := range m.Scripts {
		if s == name {
			return true
		}
	}
	return false
}

// CommonScripts returns which conventional runnable scripts the project
// declares, in a fixed order. Only names are consulted, which keeps the
// result deterministic and means a command body is never read.
func (m *PackageManifest) CommonScripts() []string {
	var out []string
	for _, name := range commonScripts {
		if m.HasScript(name) {
			out = append(out, name)
		}
	}
	return out
}

// IsNodeProject reports whether the scan found Node.js indicators.
func (r Report) IsNodeProject() bool {
	for _, f := range r.Facts {
		if f.Label == "Node.js project" {
			return true
		}
	}
	return false
}

// IsPythonProject reports whether the scan found Python indicators.
func (r Report) IsPythonProject() bool {
	for _, f := range r.Facts {
		if f.Label == "Python project" {
			return true
		}
	}
	return false
}

// PackageManager returns the package manager indicated by exactly one
// Node.js lockfile. The boolean is false when no lockfile is present or when
// the project has conflicting lockfiles; in both cases a diagnostic must not
// guess which install command is safe to recommend.
func (r Report) PackageManager() (string, bool) {
	managers := r.PackageManagers()
	if len(managers) != 1 {
		return "", false
	}
	// A declaration that contradicts the only lockfile makes either command a
	// guess. DEP-003 reports the contradiction, and until it is resolved no
	// rule offers a manager-specific command.
	if declared, ok := r.DeclaredPackageManager(); ok && declared != managers[0] {
		return "", false
	}
	return managers[0], true
}

// PackageManagers returns every manager indicated by a lockfile, in stable
// order. More than one value is evidence of an ambiguous install workflow.
func (r Report) PackageManagers() []string {
	return packageManagers(r.Present)
}

// DeclaredPackageManager returns the manager named by package.json's
// packageManager field ("pnpm@9.1.0" becomes "pnpm"), and whether that name is
// one DevDoctor can compare with a lockfile. The version and integrity hash
// after the name are dropped, and a field naming anything else is not
// interpreted rather than guessed at.
func (r Report) DeclaredPackageManager() (string, bool) {
	if r.Package == nil {
		return "", false
	}
	field := strings.TrimSpace(r.Package.PackageManager)
	if i := strings.Index(field, "@"); i > 0 {
		field = field[:i]
	}
	switch field {
	case "npm", "pnpm", "yarn", "bun":
		return field, true
	}
	return "", false
}

// marker is a path whose existence lets us claim label.
type marker struct {
	relPath string // relative to the project root, slash-separated
	label   string // what presence lets us say
}

// envExampleFiles are the names an example environment file may take, most
// conventional first. A project may ship any one of them; DevDoctor reads the
// first that exists and names it in its diagnostics.
var envExampleFiles = []string{".env.example", ".env.sample", ".env.template"}

// markers is the evidence table. One row per indicator; adding support
// for a new project type means adding rows here, nothing else.
var markers = []marker{
	// Go. go.sum is recorded because GO-003 asks whether the module's
	// checksums were recorded at all.
	{relPath: "go.mod", label: "Go project"},
	{relPath: "go.sum", label: "go.sum"},
	// Node.js
	{relPath: "package.json", label: "Node.js project"},
	{relPath: "node_modules", label: "node_modules"},
	{relPath: "package-lock.json", label: "package-lock.json"},
	{relPath: "npm-shrinkwrap.json", label: "npm-shrinkwrap.json"},
	{relPath: "pnpm-lock.yaml", label: "pnpm-lock.yaml"},
	{relPath: "yarn.lock", label: "yarn.lock"},
	{relPath: "bun.lockb", label: "bun.lockb"},
	// Python
	{relPath: "requirements.txt", label: "Python project"},
	{relPath: "pyproject.toml", label: "Python project"},
	{relPath: "setup.py", label: "Python project"},
	{relPath: "Pipfile", label: "Pipfile"},
	{relPath: "poetry.lock", label: "poetry.lock"},
	// Docker
	{relPath: "Dockerfile", label: "Docker configuration"},
	{relPath: "docker-compose.yml", label: "Docker configuration"},
	{relPath: "compose.yml", label: "Docker configuration"},
	{relPath: "compose.yaml", label: "Docker configuration"},
	{relPath: ".dockerignore", label: ".dockerignore"},
	// A vendored module builds from vendor/modules.txt and does not consult
	// go.sum, so the missing-checksum rule must be able to see it.
	{relPath: "vendor", label: "vendored dependencies"},
	// Environment files. The example file has three conventional names; all
	// are recognized, and the first present one in envExampleFiles order is
	// the one that gets read.
	{relPath: ".env", label: ".env"},
	{relPath: ".env.example", label: ".env.example"},
	{relPath: ".env.sample", label: ".env.sample"},
	{relPath: ".env.template", label: ".env.template"},
	// Local environment files hold real values, unlike the example, so their
	// presence is recorded for the rules that ask whether Git ignores them.
	{relPath: ".env.local", label: ".env.local"},
	{relPath: ".env.development", label: ".env.development"},
	{relPath: ".env.production", label: ".env.production"},
	{relPath: ".env.staging", label: ".env.staging"},
	// Python virtual environment directories
	{relPath: ".venv", label: ".venv"},
	{relPath: "venv", label: "venv"},
}

// EvidencePaths returns the marker paths whose presence means "this looks
// like a project worth tracking in Git", in marker-table order.
//
// Configuration and installed-dependency entries are left out: a scratch
// directory holds a .env, a .gitignore or a stray node_modules too, so those
// say how a project is set up, not that one exists. Everything else — a
// manifest, a lockfile, a Docker file, a vendored tree — is evidence. Deriving
// the list from the marker table keeps a new project type from needing a second
// list to be recognized.
func EvidencePaths() []string {
	configOnly := map[string]bool{
		".dockerignore":    true,
		".env":             true,
		".env.example":     true,
		".env.sample":      true,
		".env.template":    true,
		".env.local":       true,
		".env.development": true,
		".env.production":  true,
		".env.staging":     true,
	}
	out := make([]string, 0, len(markers))
	for _, m := range markers {
		if configOnly[m.relPath] || installedDirs[m.relPath] {
			continue
		}
		out = append(out, m.relPath)
	}
	return out
}

// installedDirs are the directories a package manager fills with third-party
// code. They are reproducible from the manifest, so their presence is not
// evidence of a project.
var installedDirs = map[string]bool{"node_modules": true, ".venv": true, "venv": true, "vendor": true}

// ScanPath inspects the given filesystem path. It is the disk adapter:
// everything interesting happens in scanFS.
//
// Git is a repository property, not a directory property: scanning
// `apps/web` inside a checkout is still scanning a tracked tree. The
// repository root is found by walking up from dir, and the ignore files
// above dir are read so a rule asks the same question `git check-ignore`
// would for the same path.
func ScanPath(dir string) (Report, error) {
	// os.DirFS takes an OS-form directory path and exposes it as an
	// fs.FS whose internal paths are relative to that directory.
	fsys := os.DirFS(dir)
	rep, err := scanFS(fsys, "")
	if err != nil {
		return rep, err
	}
	rep.Root = dir

	root, ok := gitRoot(dir)
	if !ok {
		return rep, nil
	}
	prefix, err := filepath.Rel(root, dir)
	if err != nil {
		return rep, fmt.Errorf("locate %q inside %q: %w", dir, root, err)
	}
	prefix = filepath.ToSlash(prefix)
	if prefix == "." {
		// dir is the repository root: scanFS already read .git,
		// info/exclude and .gitignore there.
		return rep, nil
	}

	// Everything below is evidence the scanned directory cannot see on its
	// own, because the .git entry and the ignore files live above it.
	if rep.Present == nil {
		rep.Present = map[string]bool{}
	}
	rep.Present[".git"] = true
	rep.RepoPrefix = prefix
	rep.Facts = append(rep.Facts, Fact{
		Label:  "Git repository",
		Detail: fmt.Sprintf("root is %d level(s) above", len(strings.Split(prefix, "/"))),
	})

	rules, incomplete, err := inheritedIgnoreRules(root, dir)
	if err != nil {
		return rep, err
	}
	// Rules from above come first: Git applies the closest ignore file
	// last, so a later negation can still cancel an earlier pattern.
	rep.IgnoreRules = append(rules, rep.IgnoreRules...)
	if incomplete {
		rep.IgnoreIncomplete = true
	}
	return rep, nil
}

// scanFS implements detection against any fs.FS. root is the prefix
// inside fsys under which the project lives ("" when fsys is rooted at
// the project directory itself, as os.DirFS and our tests arrange).
func scanFS(fsys fs.FS, root string) (Report, error) {
	found := map[string]bool{}   // label -> seen (drives Facts)
	present := map[string]bool{} // raw path -> exists (drives rules)

	// The root itself must exist and be a directory. A missing root is
	// a real error (imagine running devdoctor from a directory that was
	// just deleted) and must be reported, not scanned as empty. The
	// Join with "." turns root "" into ".", the FS root itself.
	rootPath := path.Join(root, ".")
	if rootInfo, err := fs.Stat(fsys, rootPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Report{Root: root}, fmt.Errorf("project root %q does not exist", root)
		}
		return Report{Root: root}, fmt.Errorf("stat project root %q: %w", root, err)
	} else if !rootInfo.IsDir() {
		return Report{Root: root}, fmt.Errorf("project root %q is not a directory", root)
	}

	// Git is special-cased: the marker is the .git entry itself (a
	// directory in normal repos, a plain file in worktrees). A file
	// that merely *contains* "git" in its name, like .gitignore, is
	// weak evidence and must not count as a repository.
	exists, err := statAny(fsys, path.Join(root, ".git"))
	if err != nil {
		return Report{Root: root}, err
	}
	if exists {
		present[".git"] = true
		found["Git repository"] = true
	}

	for _, m := range markers {
		exists, err := statAny(fsys, path.Join(root, m.relPath))
		if err != nil {
			return Report{Root: root}, err
		}
		if exists {
			present[m.relPath] = true
			found[m.label] = true
		}
	}

	// Top-level Go files are counted here rather than detected as a marker:
	// a directory of .go files with no go.mod is exactly the case the
	// module rule needs to see, and it is not otherwise a "project".
	entries, err := fs.ReadDir(fsys, rootPath)
	if err != nil {
		return Report{Root: root}, fmt.Errorf("read project root %q: %w", root, err)
	}
	goFiles := 0
	var keyFiles []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".go") {
			goFiles++
		}
		if keyMaterial(entry.Name()) {
			keyFiles = append(keyFiles, entry.Name())
		}
	}
	sort.Strings(keyFiles)

	// Rule suppressions apply to every project, including one with no
	// recognizable files, so they are read before the early return below.
	suppressed, err := readSuppressions(fsys, path.Join(root, SuppressionFile))
	if err != nil {
		return Report{Root: root}, fmt.Errorf("read %s: %w", SuppressionFile, err)
	}

	// Nothing matched is itself a useful finding, not an error.
	if len(found) == 0 {
		return Report{
			Root:       root,
			Present:    present,
			Facts:      []Fact{{Label: "plain directory", Detail: "no recognizable project files"}},
			GoFiles:    goFiles,
			KeyFiles:   keyFiles,
			Suppressed: suppressed,
		}, nil
	}

	// Git ignore evidence. A .env file that Git is not told to ignore can be
	// published by an ordinary commit, so the rules need to know whether the
	// project's ignore files cover it. Only pattern lines are read, never the
	// contents of any file they mention.
	var ignoreRules []IgnoreRule
	ignoreIncomplete := false
	if present[".git"] {
		// .git is a directory in a normal checkout and a file in a
		// worktree; only the directory has an info/exclude to read.
		if info, statErr := fs.Stat(fsys, path.Join(root, ".git")); statErr == nil && info.IsDir() {
			patterns, ok, readErr := readIgnoreFile(fsys, path.Join(root, ".git", "info", "exclude"))
			switch {
			case readErr != nil:
				ignoreIncomplete = true
			case ok:
				ignoreRules = appendRules(ignoreRules, patterns, "")
			}
		}
	}
	patterns, hasGitignore, err := readIgnoreFile(fsys, path.Join(root, ".gitignore"))
	if err != nil {
		return Report{Root: root}, fmt.Errorf("read .gitignore: %w", err)
	}
	if hasGitignore {
		present[".gitignore"] = true
		ignoreRules = appendRules(ignoreRules, patterns, "")
	}

	// .dockerignore is evidence for DOCKER-002: a build-context filter that
	// does not cover the local env files protects less than it appears to.
	// Only pattern lines are kept, exactly like the Git ignore rules.
	var dockerIgnore []string
	if present[".dockerignore"] {
		patterns, _, err := readIgnoreFile(fsys, path.Join(root, ".dockerignore"))
		if err != nil {
			return Report{Root: root}, fmt.Errorf("read .dockerignore: %w", err)
		}
		dockerIgnore = patterns
	}

	// Environment files are parsed here, in the evidence stage, so rules
	// stay pure functions of the report. env.Parse keeps only names and
	// shapes — never values — so nothing secret can reach a report, and
	// therefore nothing secret can reach the terminal.
	var envFile, envExample *env.File
	envExampleFile := ""
	if present[".env"] {
		f, err := env.ParseFS(fsys, path.Join(root, ".env"))
		if err != nil {
			return Report{Root: root}, fmt.Errorf("read .env: %w", err)
		}
		envFile = &f
	}

	// package.json is parsed only for explicit stack metadata. An invalid file
	// is useful diagnostic evidence but must not prevent the rest of the scan
	// from completing.
	var pkg *PackageManifest
	var packageErr bool
	if present["package.json"] {
		parsed, err := parsePackageManifest(fsys, path.Join(root, "package.json"))
		if err != nil {
			packageErr = true
		} else {
			pkg = &parsed
		}
	}
	// go.mod contributes two directives, read as text lines. A file that
	// cannot be read is a scan failure, the same as .env: reporting a
	// project as having no Go version when the file was unreadable would
	// be a claim we cannot support.
	var goModule *GoModule
	if present["go.mod"] {
		parsed, err := parseGoMod(fsys, path.Join(root, "go.mod"))
		if err != nil {
			return Report{Root: root}, fmt.Errorf("read go.mod: %w", err)
		}
		goModule = &parsed
	}

	// The example env file has three conventional names. Only the first one
	// present is parsed, so a project shipping both .env.example and
	// .env.template is compared against the conventional one.
	for _, name := range envExampleFiles {
		if !present[name] {
			continue
		}
		f, err := env.ParseFS(fsys, path.Join(root, name))
		if err != nil {
			return Report{Root: root}, fmt.Errorf("read %s: %w", name, err)
		}
		envExample = &f
		envExampleFile = name
		break
	}

	// Python dependencies are read for names only, exactly like package.json
	// dependencies: a rule matches declared client libraries against the ports
	// the machine is listening on.
	pythonDeps, err := pythonDependencies(fsys, root, present)
	if err != nil {
		return Report{Root: root}, fmt.Errorf("read Python dependencies: %w", err)
	}

	// Emit raw facts in a stable order (sorted), then derived
	// conclusions that only make sense given earlier evidence.
	labels := make([]string, 0, len(found))
	for label := range found {
		labels = append(labels, label)
	}
	sort.Strings(labels)

	facts := make([]Fact, 0, len(labels)+6)
	for _, label := range labels {
		facts = append(facts, Fact{Label: label})
	}

	if found["Node.js project"] {
		if detail := lockfileSummary(found); detail != "" {
			facts = append(facts, Fact{Label: "package manager", Detail: detail})
		}
		if pkg != nil {
			for _, framework := range pkg.Frameworks {
				facts = append(facts, Fact{Label: "framework", Detail: framework})
			}
			if pkg.NodeEngine != "" {
				facts = append(facts, Fact{Label: "Node.js version", Detail: pkg.NodeEngine})
			}
			if pkg.PackageManager != "" {
				facts = append(facts, Fact{Label: "declared package manager", Detail: pkg.PackageManager})
			}
			// Summarize only the conventional entry points. Script
			// commands stay out of the report entirely.
			if common := pkg.CommonScripts(); len(common) > 0 {
				facts = append(facts, Fact{Label: "scripts", Detail: strings.Join(common, ", ")})
			}
		}
	}
	if found["Go project"] && goModule != nil {
		if goModule.Module != "" {
			facts = append(facts, Fact{Label: "Go module", Detail: goModule.Module})
		}
		if goModule.Version != "" {
			facts = append(facts, Fact{Label: "Go version", Detail: goModule.Version})
		}
	}
	if found["Python project"] {
		if found[".venv"] || found["venv"] {
			facts = append(facts, Fact{Label: "Python environment", Detail: "virtual environment directory present"})
		} else {
			facts = append(facts, Fact{Label: "Python environment", Detail: "not detected"})
		}
	}

	return Report{
		Root:               root,
		Present:            present,
		Env:                envFile,
		EnvExample:         envExample,
		EnvExampleFile:     envExampleFile,
		PythonDependencies: pythonDeps,
		Package:            pkg,
		PackageErr:         packageErr,
		GoModule:           goModule,
		GoFiles:            goFiles,
		KeyFiles:           keyFiles,
		Suppressed:         suppressed,
		IgnoreRules:        ignoreRules,
		IgnoreIncomplete:   ignoreIncomplete,
		DockerIgnore:       dockerIgnore,
		Facts:              facts,
	}, nil
}

// keyMaterial reports whether a file name looks like private key material:
// a key/certificate-store extension, or one of the conventional SSH private
// key names. Names that suggest a public half (a certificate, a CA bundle, a
// "*.pub" file) are excluded, because a public certificate in a repository is
// ordinary and calling it a leaked key would be a claim the name cannot
// support.
func keyMaterial(name string) bool {
	lower := strings.ToLower(name)
	for _, marker := range []string{"public", "cert", "chain", "trust", ".pub"} {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	switch path.Ext(lower) {
	case ".pem", ".key", ".p12", ".pfx", ".pkcs12", ".jks", ".keystore", ".ppk":
		return true
	}
	switch lower {
	case "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519":
		return true
	}
	return false
}

// readIgnoreFile returns the patterns in one Git ignore file and whether that
// file exists. Blank lines and comments carry no patterns and are dropped.
// Everything else is returned as written: the caller decides what a pattern
// means, and Git's full pattern grammar is deliberately not reimplemented.
func readIgnoreFile(fsys fs.FS, name string) (patterns []string, exists bool, err error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns, true, nil
}

// readSuppressions returns the rule IDs named in .devdoctorignore, in file
// order and without duplicates.
//
// Only the first whitespace-separated token of a line counts, so a reason may
// be written after the ID and a "#" starts a comment. Entries are uppercased
// for comparison. Nothing else in the file is kept: a suppression is a rule ID,
// and the report never needs the prose around it.
func readSuppressions(fsys fs.FS, name string) ([]string, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	seen := make(map[string]bool)
	var ids []string
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		id := strings.ToUpper(fields[0])
		if seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

// parsePackageManifest reads a deliberately narrow, safe package.json view.
// The dependency maps are used only to test well-known package names; version
// strings are discarded immediately. Script values are decoded just far enough
// to prove the file is valid JSON, then dropped: a script body can contain
// tokens, credentials or machine-specific paths.
func parsePackageManifest(fsys fs.FS, name string) (PackageManifest, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return PackageManifest{}, err
	}
	var raw struct {
		Engines         map[string]string          `json:"engines"`
		PackageManager  string                     `json:"packageManager"`
		Dependencies    map[string]string          `json:"dependencies"`
		DevDependencies map[string]string          `json:"devDependencies"`
		Scripts         map[string]json.RawMessage `json:"scripts"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return PackageManifest{}, err
	}

	return PackageManifest{
		NodeEngine:     raw.Engines["node"],
		PackageManager: raw.PackageManager,
		Frameworks:     frameworks(raw.Dependencies, raw.DevDependencies),
		Dependencies:   dependencyNames(raw.Dependencies, raw.DevDependencies),
		Scripts:        scriptNames(raw.Scripts),
	}, nil
}

// dependencyNames returns every declared dependency name in sorted order.
// Names are configuration the tool needs in order to recognise a known client
// library; the version strings beside them are discarded, exactly as they are
// for framework detection.
func dependencyNames(deps, devDeps map[string]string) []string {
	seen := make(map[string]bool, len(deps)+len(devDeps))
	for name := range deps {
		seen[name] = true
	}
	for name := range devDeps {
		seen[name] = true
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// parseGoMod reads the directives DevDoctor uses and ignores the rest. go.mod
// is line-oriented ("directive argument"), so a full parser would add surface
// without adding evidence. Comments are stripped, and require entries are
// reduced to a yes/no answer: a module path and version are never retained.
func parseGoMod(fsys fs.FS, name string) (GoModule, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return GoModule{}, err
	}
	var m GoModule
	inRequire := false
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if inRequire {
			if fields[0] == ")" {
				inRequire = false
				continue
			}
			if len(fields) >= 2 {
				m.Requires = true
			}
			continue
		}
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "module":
			m.Module = fields[1]
		case "go":
			m.Version = fields[1]
		case "require":
			// A block opener carries no module; every entry inside does.
			if fields[1] == "(" {
				inRequire = true
			} else if len(fields) >= 3 {
				m.Requires = true
			}
		}
	}
	return m, nil
}

// scriptNames returns the declared script names in sorted order. Sorted so
// facts, diagnostics and JSON output are identical on every run.
func scriptNames(scripts map[string]json.RawMessage) []string {
	names := make([]string, 0, len(scripts))
	for name := range scripts {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// frameworks recognizes a small, explicit set of ecosystem markers. The
// order is intentional so facts and JSON output are deterministic.
func frameworks(deps, devDeps map[string]string) []string {
	has := func(name string) bool {
		_, inDeps := deps[name]
		_, inDevDeps := devDeps[name]
		return inDeps || inDevDeps
	}
	var out []string
	switch {
	case has("next"):
		out = append(out, "Next.js")
	case has("@vitejs/plugin-react") || has("@vitejs/plugin-vue") || has("vite"):
		out = append(out, "Vite")
	}
	if has("react") {
		out = append(out, "React")
	}
	if has("vue") {
		out = append(out, "Vue")
	}
	if has("@angular/core") {
		out = append(out, "Angular")
	}
	if has("svelte") {
		out = append(out, "Svelte")
	}
	return out
}

// statAny answers "does this path exist?" while preserving the
// three-way outcome: yes, definitely no (ErrNotExist), or unknown
// (any other error — propagate it, don't silently treat it as "no").
func statAny(fsys fs.FS, name string) (bool, error) {
	_, err := fs.Stat(fsys, name)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, fmt.Errorf("stat %s: %w", name, err)
	}
}

// lockfileSummary maps lockfile evidence to package manager names.
// More than one lockfile is worth surfacing, not hiding.
func lockfileSummary(found map[string]bool) string {
	managers := packageManagers(found)
	switch len(managers) {
	case 0:
		return ""
	case 1:
		return managers[0]
	default:
		return strings.Join(managers, " + ") + " (multiple lockfiles)"
	}
}

// packageManagers maps lockfile evidence to package-manager names in a stable
// order. It is shared by display facts and diagnostics so the tool never says
// one thing about a project while recommending another.
func packageManagers(present map[string]bool) []string {
	var managers []string
	if present["package-lock.json"] || present["npm-shrinkwrap.json"] {
		managers = append(managers, "npm")
	}
	if present["pnpm-lock.yaml"] {
		managers = append(managers, "pnpm")
	}
	if present["yarn.lock"] {
		managers = append(managers, "yarn")
	}
	if present["bun.lockb"] {
		managers = append(managers, "bun")
	}
	return managers
}
