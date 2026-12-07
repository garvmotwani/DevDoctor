package project

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// mapFS builds an in-memory filesystem from a plain map. Tests declare
// what a project looks like; no disk is involved anywhere.
func mapFS(files map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for p, content := range files {
		fsys[p] = &fstest.MapFile{Data: []byte(content)}
	}
	return fsys
}

// nodeProject is the shared fixture: a minimal Node.js project.
var nodeProject = map[string]string{
	"fakeDir/package.json": `{ "name": "demo", "version": "1.0.0" }`,
}

func merge(base, extra map[string]string) map[string]string {
	m := map[string]string{}
	for k, v := range base {
		m[k] = v
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// scan is the tiny adapter from fixture to scanFS.
func scan(t *testing.T, files map[string]string) Report {
	t.Helper()
	fsys := mapFS(files)
	// fstest.TestFS shakes the implementation of an fs.FS: Open, Stat,
	// ReadDir and globbing must agree with each other. We require every
	// path declared in the fixture to be reachable — validating MapFS
	// usage and scanFS assumptions together.
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	if err := fstest.TestFS(fsys, paths...); err != nil {
		t.Fatalf("fixture is not a valid fs.FS: %v", err)
	}
	rep, err := scanFS(fsys, "fakeDir")
	if err != nil {
		t.Fatalf("scanFS returned unexpected error: %v", err)
	}
	return rep
}

// TestScanReadsDockerIgnore checks the .dockerignore fixture reaches the report
// as pattern lines, and that the exclusion question honours the pattern shapes
// a rule asks about — including a `!` exception and a directory-only pattern.
func TestScanReadsDockerIgnore(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/Dockerfile":    "FROM alpine\n",
		"fakeDir/.dockerignore": "node_modules/\n*.env\n!keep.env\n*.log\n",
		"fakeDir/.env":          "SECRET=value\n",
	})

	want := []string{"node_modules/", "*.env", "!keep.env", "*.log"}
	if !reflect.DeepEqual(rep.DockerIgnore, want) {
		t.Fatalf("DockerIgnore = %#v, want %#v", rep.DockerIgnore, want)
	}
	for _, name := range []string{".env", "config/.env", "debug.log", "logs/debug.log"} {
		if !rep.DockerIgnores(name) {
			t.Errorf("DockerIgnores(%q) = false, want true", name)
		}
	}
	// The `!` exception cancels the earlier match, exactly as in Git and
	// Docker, and a name no pattern mentions stays in the context.
	for _, name := range []string{"keep.env", ".env.local", "Dockerfile"} {
		if rep.DockerIgnores(name) {
			t.Errorf("DockerIgnores(%q) = true, want false", name)
		}
	}
}

// TestEvidencePaths follows the marker table, so a manifest or lockfile added
// there is Git evidence without a second list, while configuration and
// installed-dependency entries stay out.
func TestEvidencePaths(t *testing.T) {
	paths := EvidencePaths()
	has := map[string]bool{}
	for _, p := range paths {
		has[p] = true
	}
	for _, want := range []string{"go.mod", "go.sum", "package.json", "Pipfile", "poetry.lock", "Dockerfile", "compose.yaml"} {
		if !has[want] {
			t.Errorf("EvidencePaths() does not contain %q", want)
		}
	}
	for _, unwanted := range []string{".env", ".env.example", ".dockerignore", "node_modules", ".venv", "vendor"} {
		if has[unwanted] {
			t.Errorf("EvidencePaths() contains %q, which is not proof of a project", unwanted)
		}
	}
}

func wantLabels(t *testing.T, rep Report, present, absent []string) {
	t.Helper()
	joined := make([]string, 0, len(rep.Facts))
	for _, f := range rep.Facts {
		joined = append(joined, f.Label+" | "+f.Detail)
	}
	got := strings.Join(joined, "\n")
	for _, want := range present {
		if !strings.Contains(got, want) {
			t.Errorf("expected fact containing %q, got:\n%s", want, got)
		}
	}
	for _, no := range absent {
		if strings.Contains(got, no) {
			t.Errorf("expected NO fact containing %q, got:\n%s", no, got)
		}
	}
}

func TestScanReadsSuppressions(t *testing.T) {
	fsys := fstest.MapFS{
		"package.json": &fstest.MapFile{Data: []byte(`{}`)},
		".devdoctorignore": &fstest.MapFile{Data: []byte(
			"# rules this project deliberately ignores\n\n" +
				"git-001  tracked in a private tracker\n" +
				"PORT-001 # noisy on this machine\n" +
				"GIT-001\n")},
	}

	rep, err := scanFS(fsys, "")
	if err != nil {
		t.Fatalf("scanFS: %v", err)
	}

	want := []string{"GIT-001", "PORT-001"}
	if !reflect.DeepEqual(rep.Suppressed, want) {
		t.Errorf("Suppressed = %v, want %v", rep.Suppressed, want)
	}
}

func TestScanReadsSuppressionsInPlainDirectory(t *testing.T) {
	// A directory with nothing recognizable still gets its suppressions read,
	// so the early return cannot silently drop them.
	fsys := fstest.MapFS{
		".devdoctorignore": &fstest.MapFile{Data: []byte("GIT-001\n")},
	}

	rep, err := scanFS(fsys, "")
	if err != nil {
		t.Fatalf("scanFS: %v", err)
	}
	if len(rep.Suppressed) != 1 || rep.Suppressed[0] != "GIT-001" {
		t.Errorf("Suppressed = %v, want [GIT-001]", rep.Suppressed)
	}
}

func TestScanWithoutSuppressionFile(t *testing.T) {
	rep, err := scanFS(fstest.MapFS{"go.mod": &fstest.MapFile{Data: []byte("module demo\n")}}, "")
	if err != nil {
		t.Fatalf("scanFS: %v", err)
	}
	if rep.Suppressed != nil {
		t.Errorf("Suppressed = %v, want none", rep.Suppressed)
	}
}

// TestScanReadsExampleEnvFileNames covers the three conventional names: the
// file that gets read is the first present one, and the report names it.
func TestScanReadsExampleEnvFileNames(t *testing.T) {
	cases := []struct {
		name     string
		files    map[string]string
		wantFile string
		wantKeys []string
	}{
		{
			name:     "conventional example",
			files:    map[string]string{"fakeDir/.env.example": "A=\n"},
			wantFile: ".env.example",
			wantKeys: []string{"A"},
		},
		{
			name:     "sample",
			files:    map[string]string{"fakeDir/.env.sample": "B=\n"},
			wantFile: ".env.sample",
			wantKeys: []string{"B"},
		},
		{
			name:     "template",
			files:    map[string]string{"fakeDir/.env.template": "C=\n"},
			wantFile: ".env.template",
			wantKeys: []string{"C"},
		},
		{
			// A project that ships both is compared against the most
			// conventional name, not whichever the filesystem returned
			// first.
			name: "conventional name wins",
			files: map[string]string{
				"fakeDir/.env.example":  "A=\n",
				"fakeDir/.env.template": "C=\n",
			},
			wantFile: ".env.example",
			wantKeys: []string{"A"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := scan(t, tc.files)
			if rep.EnvExample == nil {
				t.Fatalf("EnvExample is nil, want %s parsed", tc.wantFile)
			}
			if rep.EnvExampleFile != tc.wantFile {
				t.Errorf("EnvExampleFile = %q, want %q", rep.EnvExampleFile, tc.wantFile)
			}
			if !reflect.DeepEqual(rep.EnvExample.Keys, tc.wantKeys) {
				t.Errorf("example keys = %v, want %v", rep.EnvExample.Keys, tc.wantKeys)
			}
		})
	}
}

func TestScanNodeProject(t *testing.T) {
	rep := scan(t, nodeProject)
	wantLabels(t, rep,
		[]string{"Node.js project"},
		[]string{"Python project", "plain directory"},
	)
	if !rep.IsNodeProject() {
		t.Errorf("IsNodeProject() = false, want true")
	}
}

func TestScanPackageManagerFromLockfile(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"npm", merge(nodeProject, map[string]string{"fakeDir/package-lock.json": ""}), "npm"},
		{"pnpm", merge(nodeProject, map[string]string{"fakeDir/pnpm-lock.yaml": ""}), "pnpm"},
		{"yarn", merge(nodeProject, map[string]string{"fakeDir/yarn.lock": ""}), "yarn"},
		{
			"mixed lockfiles are surfaced, not hidden",
			merge(nodeProject, map[string]string{
				"fakeDir/package-lock.json": "",
				"fakeDir/pnpm-lock.yaml":    "",
			}),
			"multiple lockfiles",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := scan(t, tc.files)
			wantLabels(t, rep, []string{tc.want}, nil)
		})
	}
}

func TestDeclaredPackageManager(t *testing.T) {
	cases := []struct {
		name       string
		field      string
		manager    string
		recognized bool
	}{
		{"name with version", "pnpm@9.1.0", "pnpm", true},
		{"name with version and hash", "yarn@4.1.0+sha512.abc", "yarn", true},
		{"name alone", "bun", "bun", true},
		{"whitespace", "  npm@10.2.0  ", "npm", true},
		{"unknown manager", "corepack@0.29.4", "", false},
		{"empty field", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := Report{Package: &PackageManifest{PackageManager: tc.field}}
			got, ok := rep.DeclaredPackageManager()
			if ok != tc.recognized || got != tc.manager {
				t.Errorf("DeclaredPackageManager() with %q = (%q, %v), want (%q, %v)",
					tc.field, got, ok, tc.manager, tc.recognized)
			}
		})
	}

	if _, ok := (Report{}).DeclaredPackageManager(); ok {
		t.Error("a report without a manifest should declare nothing")
	}
}

func TestPackageManagerWithholdsContradictedDeclaration(t *testing.T) {
	rep := Report{
		Present: map[string]bool{"package.json": true, "package-lock.json": true},
		Package: &PackageManifest{PackageManager: "pnpm@9.1.0"},
	}
	if manager, ok := rep.PackageManager(); ok {
		t.Errorf("PackageManager() = %q, want no answer while the declaration contradicts the lockfile", manager)
	}

	// The same declaration next to its own lockfile is the one case where
	// naming a command is safe.
	rep.Present = map[string]bool{"package.json": true, "pnpm-lock.yaml": true}
	if manager, ok := rep.PackageManager(); !ok || manager != "pnpm" {
		t.Errorf("PackageManager() = (%q, %v), want (pnpm, true)", manager, ok)
	}
}

func TestScanNodeWithoutLockfileHasNoManager(t *testing.T) {
	rep := scan(t, nodeProject)
	wantLabels(t, rep, nil, []string{"package manager"})
}

func TestScanPackageManifestFacts(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/package.json": `{
          "engines":{"node":">=20"},
          "packageManager":"pnpm@9.15.0",
          "dependencies":{"next":"15.0.0","react":"19.0.0"},
          "devDependencies":{"typescript":"5.0.0"}
        }`,
	})
	wantLabels(t, rep, []string{"Next.js", "React", ">=20", "pnpm@9.15.0"}, nil)
	if rep.Package == nil {
		t.Fatal("expected package manifest")
	}
	if got := strings.Join(rep.Package.Frameworks, ","); got != "Next.js,React" {
		t.Errorf("Frameworks = %q", got)
	}
}

func TestScanInvalidPackageManifestDoesNotAbort(t *testing.T) {
	rep := scan(t, map[string]string{"fakeDir/package.json": `{"name":`})
	if !rep.PackageErr || rep.Package != nil {
		t.Errorf("PackageErr/Package = %v/%+v, want true/nil", rep.PackageErr, rep.Package)
	}
}

func TestScanReadsGitIgnorePatterns(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/.git/config": "[core]\n",
		"fakeDir/.gitignore":  "# local only\n\nnode_modules\n.env.local\n",
		"fakeDir/.env":        "TOKEN=abc123\n",
	})
	var patterns []string
	for _, rule := range rep.IgnoreRules {
		patterns = append(patterns, rule.Pattern)
	}
	if got := strings.Join(patterns, ","); got != "node_modules,.env.local" {
		t.Errorf("IgnoreRules patterns = %q, want comments and blank lines dropped", got)
	}
	if !rep.Present[".gitignore"] {
		t.Error("expected .gitignore to be recorded as present")
	}
	if !rep.Ignores(".env.local") {
		t.Error("expected .env.local to be ignored")
	}
	if rep.Ignores(".env") {
		t.Error("expected .env NOT to be ignored")
	}
}

// TestIgnoresDirHonoursDirectoryPatterns keeps the installed-directory rule
// honest: `node_modules/` is a directory-only pattern, so it covers the
// directory and still does not cover a file of the same name.
func TestIgnoresDirHonoursDirectoryPatterns(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/.git/config": "[core]\n",
		"fakeDir/.gitignore":  "node_modules/\nbuild/\n",
	})
	if !rep.IgnoresDir("node_modules") {
		t.Error("expected node_modules/ to ignore the node_modules directory")
	}
	if !rep.IgnoresDir("build") {
		t.Error("expected build/ to ignore the build directory")
	}
	if rep.Ignores("node_modules") {
		t.Error("a directory-only pattern must not claim a file is ignored")
	}
	if rep.IgnoresDir("src") {
		t.Error("expected src NOT to be ignored")
	}
}

func TestScanReadsGitInfoExclude(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/.git/info/exclude": ".env\n",
		"fakeDir/.env":              "TOKEN=abc123\n",
	})
	if !rep.Ignores(".env") {
		t.Error("expected .git/info/exclude to count as ignore evidence")
	}
	if rep.IgnoreIncomplete {
		t.Error("IgnoreIncomplete = true, want false")
	}
}

// TestScanGitWorktreeFileIsNotAnError covers a .git *file* (worktrees and
// submodules): it has no info/exclude to read, and that must not fail the scan
// or be mistaken for an unreadable ignore file.
func TestScanGitWorktreeFileIsNotAnError(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/.git": "gitdir: ../.git/worktrees/wt\n",
		"fakeDir/.env": "TOKEN=abc123\n",
	})
	if rep.IgnoreIncomplete {
		t.Error("IgnoreIncomplete = true, want false")
	}
	if rep.Ignores(".env") {
		t.Error("expected .env NOT to be ignored")
	}
}

func TestScanPythonProject(t *testing.T) {
	files := map[string]string{
		"fakeDir/requirements.txt": "requests==2.31.0\n",
	}
	rep := scan(t, files)
	wantLabels(t, rep,
		[]string{"Python project", "not detected"},
		[]string{"Node.js project"},
	)
	if !rep.IsPythonProject() {
		t.Errorf("IsPythonProject() = false, want true")
	}
}

func TestScanPythonWithVenv(t *testing.T) {
	files := map[string]string{
		"fakeDir/requirements.txt": "requests==2.31.0\n",
		"fakeDir/.venv/pyvenv.cfg": "home = /usr/bin\n",
	}
	rep := scan(t, files)
	wantLabels(t, rep,
		[]string{"virtual environment directory present"},
		[]string{"not detected"},
	)
}

func TestScanDockerAndEnvFiles(t *testing.T) {
	files := map[string]string{
		"fakeDir/Dockerfile":        "FROM node:22\n",
		"fakeDir/compose.yml":       "services: {}\n",
		"fakeDir/.env":              "SECRET_TOKEN=abc123\n", // parsed for names only
		"fakeDir/.env.example":      "SECRET_TOKEN=\n",
		"fakeDir/package.json":      "{}",
		"fakeDir/package-lock.json": "{}",
	}
	rep := scan(t, files)
	wantLabels(t, rep,
		[]string{"Docker configuration", ".env", ".env.example", "npm"},
		nil,
	)
}

// TestScanParsesEnvNamesOnly is the scanner half of the "never print a
// secret" guarantee: names and emptiness are kept, values are not.
func TestScanParsesEnvNamesOnly(t *testing.T) {
	const secret = "supersecret123"
	files := map[string]string{
		"fakeDir/.env":         "DATABASE_PASSWORD=" + secret + "\nPORT=\n",
		"fakeDir/.env.example": "DATABASE_PASSWORD=\nPORT=8000\n",
	}
	rep := scan(t, files)

	if rep.Env == nil || rep.EnvExample == nil {
		t.Fatalf("expected both env files to be parsed: %+v", rep)
	}
	if !rep.Env.Has("DATABASE_PASSWORD") {
		t.Error("expected DATABASE_PASSWORD to be recorded by name")
	}
	if got := strings.Join(rep.Env.Empty, ","); got != "PORT" {
		t.Errorf("Empty = %q, want \"PORT\"", got)
	}
	if got := strings.Join(rep.EnvExample.Keys, ","); got != "DATABASE_PASSWORD,PORT" {
		t.Errorf("example Keys = %q", got)
	}
	// The report is what later stages (and the terminal) see; no value
	// text may survive inside it.
	dump := fmt.Sprintf("%+v", rep)
	for _, value := range []string{secret, "8000"} {
		if strings.Contains(dump, value) {
			t.Fatalf("report still contains value %q: %s", value, dump)
		}
	}
}

func TestScanEnvExampleWithoutEnvFile(t *testing.T) {
	files := map[string]string{
		"fakeDir/.env.example": "API_KEY=\n",
	}
	rep := scan(t, files)
	if rep.Env != nil {
		t.Errorf(".env should be nil when absent, got %+v", rep.Env)
	}
	if rep.EnvExample == nil || !rep.EnvExample.Has("API_KEY") {
		t.Errorf("expected .env.example to be parsed, got %+v", rep.EnvExample)
	}
}

func TestScanGitRepository(t *testing.T) {
	files := map[string]string{
		"fakeDir/.git/HEAD": "ref: refs/heads/main\n",
		"fakeDir/main.go":   "package main\n",
	}
	rep := scan(t, files)
	wantLabels(t, rep, []string{"Git repository"}, nil)
}

func TestScanGitignoreIsNotAGitRepository(t *testing.T) {
	files := map[string]string{
		"fakeDir/.gitignore": "node_modules/\n",
	}
	rep := scan(t, files)
	wantLabels(t, rep,
		[]string{"plain directory"},
		[]string{"Git repository"},
	)
}

func TestScanEmptyDirectory(t *testing.T) {
	files := map[string]string{
		"fakeDir/notes.txt": "not a project\n",
	}
	rep := scan(t, files)
	wantLabels(t, rep,
		[]string{"plain directory"},
		[]string{"Node.js project", "Python project", "Git repository"},
	)
}

// TestScanCollectsKeyShapedFiles covers the evidence SEC-002 needs: the names
// of private-key-shaped files at the root, and nothing from inside them.
func TestScanCollectsKeyShapedFiles(t *testing.T) {
	const body = "not a real key body"
	rep := scan(t, map[string]string{
		"fakeDir/.git/HEAD":  "ref: refs/heads/main\n",
		"fakeDir/server.pem": body,
		"fakeDir/id_rsa":     body,
		"fakeDir/client.key": body,
		"fakeDir/cert.pem":   body, // public certificate
		"fakeDir/public.pem": body,
		"fakeDir/id_rsa.pub": body, // public half
		"fakeDir/notes.txt":  "plain file\n",
	})
	if got, want := strings.Join(rep.KeyFiles, ","), "client.key,id_rsa,server.pem"; got != want {
		t.Errorf("KeyFiles = %q, want %q", got, want)
	}
	if strings.Contains(fmt.Sprintf("%+v", rep), body) {
		t.Errorf("key file contents leaked into the report: %+v", rep.KeyFiles)
	}
}

func TestScanRecordsLocalEnvFilesNamesOnly(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/.env.local":      "TOKEN=abc123\n",
		"fakeDir/.env.production": "TOKEN=abc123\n",
	})
	for _, name := range []string{".env.local", ".env.production"} {
		if !rep.Present[name] {
			t.Errorf("expected %s to be recorded as present", name)
		}
	}
	// Sibling env files are evidence, not configuration DevDoctor parses.
	if rep.Env != nil {
		t.Errorf(".env should stay nil, got %+v", rep.Env)
	}
	wantLabels(t, rep, []string{".env.local", ".env.production"}, nil)
}

func TestScanRejectsMissingRoot(t *testing.T) {
	// A root that does not exist at all is an error — distinct from a
	// root that exists but contains no recognizable project files.
	fsys := mapFS(map[string]string{"file.txt": "x"})
	_, err := scanFS(fsys, "nowhere")
	if err == nil {
		t.Fatal("expected an error for a missing root, got nil")
	}
}

func TestScanEmptyRootIsFSRoot(t *testing.T) {
	// root "" means: the project is the FS root itself. This is how
	// ScanPath wires the real disk (os.DirFS), so it must work here too.
	rep, err := scanFS(mapFS(map[string]string{
		"package.json":      "{}",
		"package-lock.json": "{}",
	}), "")
	if err != nil {
		t.Fatalf("scanFS with empty root returned error: %v", err)
	}
	wantLabels(t, rep, []string{"Node.js project", "npm"}, nil)
}

func TestScanKeepsScriptNamesOnly(t *testing.T) {
	// A script body can hold tokens and machine-specific paths, so the
	// scanner must keep the name and drop everything after it.
	const secret = "sk-live-SCRIPT-SECRET-12345"
	rep := scan(t, map[string]string{
		"fakeDir/package.json": `{"scripts":{
          "test":"jest",
          "build":"vite build --token ` + secret + `",
          "dev":"vite --host 0.0.0.0"
        }}`,
	})
	if rep.Package == nil {
		t.Fatal("expected a parsed package manifest")
	}
	if got, want := strings.Join(rep.Package.Scripts, ","), "build,dev,test"; got != want {
		t.Fatalf("Scripts = %q, want %q (sorted names only)", got, want)
	}
	// Neither the manifest nor the facts a renderer sees may carry a body.
	for _, surface := range []string{fmt.Sprintf("%v", rep), fmt.Sprintf("%v", rep.Facts)} {
		if strings.Contains(surface, secret) || strings.Contains(surface, "vite build") {
			t.Errorf("script command body leaked into the report: %s", surface)
		}
	}
}

func TestScanScriptFactSummarizesCommonScripts(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/package.json": `{"scripts":{
          "dev":"next dev",
          "start":"next start",
          "build":"next build",
          "test":"jest",
          "lint":"eslint ."
        }}`,
	})
	// Only the conventional entry points are summarized; "lint" is not one.
	wantLabels(t, rep, []string{"scripts | dev, start, build, test"}, []string{"scripts | dev, start, build, test, lint"})
}

func TestScanWithoutCommonScriptsHasNoScriptFact(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/package.json": `{"scripts":{"lint":"eslint ."}}`,
	})
	wantLabels(t, rep, nil, []string{"scripts |"})
}

func TestScanToleratesNonStringScriptValues(t *testing.T) {
	// Invalid values are the manifest's problem, not a scanner crash; the
	// name is still readable evidence.
	rep := scan(t, map[string]string{
		"fakeDir/package.json": `{"scripts":{"build":{"nested":true}}}`,
	})
	if rep.Package == nil || rep.PackageErr {
		t.Fatalf("Package/PackageErr = %v/%v, want a parsed manifest", rep.Package, rep.PackageErr)
	}
	if got := strings.Join(rep.Package.Scripts, ","); got != "build" {
		t.Errorf("Scripts = %q, want \"build\"", got)
	}
}

func TestScanScriptFactsAreDeterministic(t *testing.T) {
	files := map[string]string{
		"fakeDir/package.json": `{"engines":{"node":">=20"},"scripts":{
          "test":"jest","build":"tsc","dev":"vite","start":"node ."
        }}`,
	}
	first := scan(t, files)
	second := scan(t, files)
	if !reflect.DeepEqual(first.Package, second.Package) {
		t.Errorf("manifest differs between scans:\n%+v\n%+v", first.Package, second.Package)
	}
	if !reflect.DeepEqual(first.Facts, second.Facts) {
		t.Errorf("facts differ between scans:\n%+v\n%+v", first.Facts, second.Facts)
	}
}
