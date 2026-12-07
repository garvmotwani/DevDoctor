package diagnostics

import (
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/env"
	"github.com/garvmotwani/DevDoctor/internal/project"
)

// report builds a Report carrying only the evidence rules read.
// No filesystem, no scanner: these tests exercise the rules alone.
func report(present ...string) project.Report {
	m := map[string]bool{}
	for _, p := range present {
		m[p] = true
	}
	return project.Report{Present: m}
}

// envReport builds a report for the environment rules. A nil argument
// means "that file does not exist", which is exactly how the scanner
// signals absence.
func envReport(envFile, example *env.File) project.Report {
	present := map[string]bool{}
	if envFile != nil {
		present[".env"] = true
	}
	if example != nil {
		present[".env.example"] = true
	}
	rep := project.Report{Present: present, Env: envFile, EnvExample: example}
	if example != nil {
		rep.EnvExampleFile = ".env.example"
	}
	return rep
}

// exampleReport builds the evidence for a project whose example env file has a
// non-conventional name.
func exampleReport(name string, envFile, example *env.File) project.Report {
	rep := envReport(envFile, example)
	rep.Present = map[string]bool{".env": envFile != nil, name: example != nil}
	rep.EnvExampleFile = name
	return rep
}

// wantOne asserts exactly one diagnostic was produced and that it
// carries the expected identity (ID, severity, fix).
func wantOne(t *testing.T, got []Diagnostic, id string, sev Severity, fix string) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(got), got)
	}
	d := got[0]
	if d.ID != id {
		t.Errorf("ID = %q, want %q", d.ID, id)
	}
	if d.Severity != sev {
		t.Errorf("Severity = %v, want %v", d.Severity, sev)
	}
	if d.SuggestedFix != fix {
		t.Errorf("SuggestedFix = %q, want %q", d.SuggestedFix, fix)
	}
	if d.Title == "" || d.Description == "" || d.Evidence == "" {
		t.Errorf("diagnostic has empty text fields: %+v", d)
	}
	// Every rule must be able to say how it decided, so --explain and the
	// dashboard's disclosure never show an empty box.
	if d.Explanation == "" {
		t.Errorf("%s has no Explanation", d.ID)
	}
}

func wantNone(t *testing.T, got []Diagnostic) {
	t.Helper()
	if len(got) != 0 {
		t.Fatalf("got %d diagnostics, want 0: %+v", len(got), got)
	}
}

func TestMissingNodeModules(t *testing.T) {
	cases := []struct {
		name string
		rep  project.Report
		want bool // expect the diagnostic
		fix  string
	}{
		{"npm lockfile", report("package.json", "package-lock.json"), true, "npm install"},
		{"pnpm lockfile", report("package.json", "pnpm-lock.yaml"), true, "pnpm install"},
		{"yarn lockfile", report("package.json", "yarn.lock"), true, "yarn install"},
		{"bun lockfile", report("package.json", "bun.lockb"), true, "bun install"},
		{"no lockfile does not guess", report("package.json"), true, ""},
		{"multiple lockfiles do not guess", report("package.json", "package-lock.json", "yarn.lock"), true, ""},
		{"package.json with node_modules", report("package.json", "node_modules"), false, ""},
		{"no package.json at all", report(), false, ""},
		{"lockfile alone is weak evidence", report("package-lock.json"), false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := missingNodeModules(tc.rep)
			if tc.want {
				wantOne(t, got, "DEP-001", SeverityWarning, tc.fix)
			} else {
				wantNone(t, got)
			}
		})
	}
}

func TestPackageManifestDiagnostics(t *testing.T) {
	t.Run("invalid JSON is an error", func(t *testing.T) {
		got := invalidPackageManifest(project.Report{PackageErr: true})
		wantOne(t, got, "PKG-001", SeverityError, "Fix the JSON syntax in package.json")
	})
	t.Run("valid or absent manifest is quiet", func(t *testing.T) {
		wantNone(t, invalidPackageManifest(project.Report{}))
	})
	t.Run("conflicting lockfiles are a warning", func(t *testing.T) {
		got := conflictingLockfiles(report("package-lock.json", "yarn.lock"))
		wantOne(t, got, "DEP-002", SeverityWarning, "Choose one package manager and remove the obsolete lockfiles")
		if !strings.Contains(got[0].Evidence, "npm, yarn") {
			t.Errorf("Evidence = %q", got[0].Evidence)
		}
	})
	t.Run("one lockfile is quiet", func(t *testing.T) {
		wantNone(t, conflictingLockfiles(report("pnpm-lock.yaml")))
	})
}

// managerReport builds a report whose package.json parsed cleanly, with the
// given packageManager field. Lockfile evidence still comes from Present.
func managerReport(declared string, present ...string) project.Report {
	rep := report(present...)
	rep.Package = &project.PackageManifest{PackageManager: declared}
	return rep
}

func TestDeclaredManagerConflict(t *testing.T) {
	cases := []struct {
		name string
		rep  project.Report
		want bool
	}{
		{
			// The declaration is the field's name only; the version and
			// hash beside it are never part of the comparison.
			name: "pnpm declared, npm lockfile",
			rep:  managerReport("pnpm@9.1.0+sha512.abc", "package.json", "package-lock.json"),
			want: true,
		},
		{
			name: "yarn declared, pnpm lockfile",
			rep:  managerReport("yarn@4.1.0", "package.json", "pnpm-lock.yaml"),
			want: true,
		},
		{
			name: "matching declaration",
			rep:  managerReport("pnpm@9.1.0", "package.json", "pnpm-lock.yaml"),
			want: false,
		},
		{
			name: "no lockfile yet",
			rep:  managerReport("pnpm@9.1.0", "package.json"),
			want: false,
		},
		{
			// Several lockfiles are DEP-002's finding; adding a second
			// warning for the same evidence would just repeat it.
			name: "conflicting lockfiles",
			rep:  managerReport("pnpm@9.1.0", "package.json", "package-lock.json", "yarn.lock"),
			want: false,
		},
		{
			name: "unrecognized manager name",
			rep:  managerReport("corepack@0.29.4", "package.json", "package-lock.json"),
			want: false,
		},
		{
			name: "no packageManager field",
			rep:  managerReport("", "package.json", "yarn.lock"),
			want: false,
		},
		{
			name: "no manifest",
			rep:  project.Report{Present: map[string]bool{"package-lock.json": true}},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := declaredManagerConflict(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			// No fix: choosing a manager is the author's decision.
			wantOne(t, got, "DEP-003", SeverityWarning, "")
			if !strings.Contains(got[0].Evidence, "packageManager") {
				t.Errorf("Evidence = %q, want the declared field named", got[0].Evidence)
			}
			if !strings.Contains(got[0].Description, "pnpm") && !strings.Contains(got[0].Description, "yarn") {
				t.Errorf("Description = %q, want the declared manager", got[0].Description)
			}
		})
	}
}

// TestConflictingDeclarationWithholdsInstallFix keeps the two rules from
// contradicting each other: when the declaration and the lockfile disagree,
// DEP-001 must not suggest the lockfile's install command.
func TestConflictingDeclarationWithholdsInstallFix(t *testing.T) {
	rep := managerReport("pnpm@9.1.0", "package.json", "package-lock.json")

	got := missingNodeModules(rep)
	wantOne(t, got, "DEP-001", SeverityWarning, "")
	if !strings.Contains(got[0].Description, "could not identify one package manager") {
		t.Errorf("Description = %q, want the reason the fix is withheld", got[0].Description)
	}
}

func TestMissingPythonEnvironment(t *testing.T) {
	cases := []struct {
		name string
		rep  project.Report
		want bool
	}{
		{"requirements.txt without venv", report("requirements.txt"), true},
		{"pyproject.toml without venv", report("pyproject.toml"), true},
		{"setup.py without venv", report("setup.py"), true},
		{".venv present", report("requirements.txt", ".venv"), false},
		{"venv present", report("requirements.txt", "venv"), false},
		{"no python files", report(), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := missingPythonEnvironment(tc.rep)
			if tc.want {
				// Info severity, no fix: this rule reports, it does not prescribe.
				wantOne(t, got, "PY-001", SeverityInfo, "")
			} else {
				wantNone(t, got)
			}
		})
	}
}

func TestMissingGitRepository(t *testing.T) {
	cases := []struct {
		name string
		rep  project.Report
		want bool
	}{
		{"node project without git", report("package.json"), true},
		{"python project without git", report("requirements.txt"), true},
		{"go module without git", report("go.mod"), true},
		{"go checksums without git", report("go.sum"), true},
		{"pipfile without git", report("Pipfile"), true},
		{"poetry lock without git", report("poetry.lock"), true},
		{"node lockfile without git", report("package-lock.json"), true},
		{"docker project without git", report("Dockerfile"), true},
		{"git present", report("package.json", ".git"), false},
		{"plain directory", report(), false},
		{".env alone is weak evidence", report(".env"), false},
		{".gitignore alone is weak evidence", report(".gitignore"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := missingGitRepository(tc.rep)
			if tc.want {
				wantOne(t, got, "GIT-001", SeverityInfo, "git init")
			} else {
				wantNone(t, got)
			}
		})
	}
}

func TestMissingEnvFile(t *testing.T) {
	cases := []struct {
		name string
		rep  project.Report
		want bool
	}{
		{"example without .env", envReport(nil, &env.File{Keys: []string{"API_KEY"}}), true},
		{"both present", envReport(&env.File{Keys: []string{"API_KEY"}}, &env.File{Keys: []string{"API_KEY"}}), false},
		{".env only", envReport(&env.File{Keys: []string{"API_KEY"}}, nil), false},
		{"neither present", envReport(nil, nil), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := missingEnvFile(tc.rep)
			if tc.want {
				// No fix: copying a file is platform-specific and is
				// never executed by DevDoctor.
				wantOne(t, got, "ENV-001", SeverityWarning, "")
			} else {
				wantNone(t, got)
			}
		})
	}
}

func TestMissingEnvKeys(t *testing.T) {
	cases := []struct {
		name    string
		rep     project.Report
		want    bool
		wantTxt string // substring that must appear in Evidence
	}{
		{
			name:    "one key missing",
			rep:     envReport(&env.File{Keys: []string{"A"}}, &env.File{Keys: []string{"A", "B"}}),
			want:    true,
			wantTxt: "B",
		},
		{
			name:    "two keys missing",
			rep:     envReport(&env.File{Keys: []string{"A"}}, &env.File{Keys: []string{"A", "B", "C"}}),
			want:    true,
			wantTxt: "B, C",
		},
		{
			name: "all keys present",
			rep:  envReport(&env.File{Keys: []string{"A", "B"}}, &env.File{Keys: []string{"A", "B"}}),
			want: false,
		},
		{
			name: "no .env at all: ENV-001 covers that case",
			rep:  envReport(nil, &env.File{Keys: []string{"A"}}),
			want: false,
		},
		{
			name: "no example file",
			rep:  envReport(&env.File{Keys: []string{"A"}}, nil),
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := missingEnvKeys(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			wantOne(t, got, "ENV-002", SeverityWarning, "")
			if !strings.Contains(got[0].Evidence, tc.wantTxt) {
				t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, tc.wantTxt)
			}
		})
	}
}

func TestEmptyEnvVariables(t *testing.T) {
	cases := []struct {
		name string
		rep  project.Report
		want bool
	}{
		{
			name: "one empty variable",
			rep:  envReport(&env.File{Keys: []string{"A"}, Empty: []string{"A"}}, nil),
			want: true,
		},
		{
			name: "no empty variables",
			rep:  envReport(&env.File{Keys: []string{"A"}}, nil),
			want: false,
		},
		{
			name: "no .env file",
			rep:  envReport(nil, nil),
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := emptyEnvVariables(tc.rep)
			if tc.want {
				wantOne(t, got, "ENV-003", SeverityWarning, "")
				if !strings.Contains(got[0].Evidence, "A") {
					t.Errorf("Evidence = %q, want variable name", got[0].Evidence)
				}
			} else {
				wantNone(t, got)
			}
		})
	}
}

func TestMalformedEnvLines(t *testing.T) {
	cases := []struct {
		name string
		rep  project.Report
		want bool
	}{
		{
			name: "malformed lines",
			rep:  envReport(&env.File{Malformed: []int{3, 7}}, nil),
			want: true,
		},
		{
			name: "clean file",
			rep:  envReport(&env.File{Keys: []string{"A"}}, nil),
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := malformedEnvLines(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			wantOne(t, got, "ENV-004", SeverityWarning, "")
			// Line numbers only: never the line contents, which may
			// hold a secret.
			for _, want := range []string{"line 3", "line 7"} {
				if !strings.Contains(got[0].Evidence, want) {
					t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, want)
				}
			}
		})
	}
}

func TestUndocumentedEnvKeys(t *testing.T) {
	cases := []struct {
		name    string
		rep     project.Report
		want    bool
		wantTxt string
	}{
		{
			name:    "one undocumented name",
			rep:     envReport(&env.File{Keys: []string{"A", "B"}}, &env.File{Keys: []string{"A"}}),
			want:    true,
			wantTxt: "B",
		},
		{
			name:    "two undocumented names",
			rep:     envReport(&env.File{Keys: []string{"A", "B", "C"}}, &env.File{Keys: []string{"A"}}),
			want:    true,
			wantTxt: "B, C",
		},
		{
			name: "every name documented",
			rep:  envReport(&env.File{Keys: []string{"A", "B"}}, &env.File{Keys: []string{"A", "B"}}),
			want: false,
		},
		{
			name: "example documents more than .env sets",
			rep:  envReport(&env.File{Keys: []string{"A"}}, &env.File{Keys: []string{"A", "B"}}),
			want: false,
		},
		{
			// Without an example file there is nothing to be undocumented
			// against; that is ENV-001's territory.
			name: "no example file",
			rep:  envReport(&env.File{Keys: []string{"A"}}, nil),
			want: false,
		},
		{
			name: "no .env file",
			rep:  envReport(nil, &env.File{Keys: []string{"A"}}),
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := undocumentedEnvKeys(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			// Information: a machine-local override looks exactly like a
			// forgotten setting, so this is not called a fault.
			wantOne(t, got, "ENV-006", SeverityInfo, "")
			if !strings.Contains(got[0].Evidence, tc.wantTxt) {
				t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, tc.wantTxt)
			}
		})
	}
}

// TestEnvRulesNameTheExampleFile checks that the rules talk about the file the
// project actually ships: a project with .env.sample must never be told about a
// .env.example it does not have.
func TestEnvRulesNameTheExampleFile(t *testing.T) {
	for _, name := range []string{".env.sample", ".env.template"} {
		t.Run(name, func(t *testing.T) {
			// ENV-002: the example declares B, .env does not set it.
			env002 := missingEnvKeys(exampleReport(name,
				&env.File{Keys: []string{"A"}},
				&env.File{Keys: []string{"A", "B"}},
			))
			wantOne(t, env002, "ENV-002", SeverityWarning, "")
			if !strings.Contains(env002[0].Evidence, name) {
				t.Errorf("ENV-002 evidence = %q, want %q", env002[0].Evidence, name)
			}

			// ENV-006: .env sets B, the example never mentions it.
			env006 := undocumentedEnvKeys(exampleReport(name,
				&env.File{Keys: []string{"A", "B"}},
				&env.File{Keys: []string{"A"}},
			))
			wantOne(t, env006, "ENV-006", SeverityInfo, "")
			if !strings.Contains(env006[0].Title, name) || !strings.Contains(env006[0].Evidence, name) {
				t.Errorf("ENV-006 should name %q, got title %q evidence %q", name, env006[0].Title, env006[0].Evidence)
			}

			sec001 := envExampleHasValues(exampleReport(name, nil, &env.File{
				Keys:      []string{"API_KEY"},
				Populated: []string{"API_KEY"},
			}))
			wantOne(t, sec001, "SEC-001", SeverityWarning, "")
			if !strings.Contains(sec001[0].Title, name) || !strings.Contains(sec001[0].Evidence, name) {
				t.Errorf("SEC-001 should name %q, got title %q evidence %q", name, sec001[0].Title, sec001[0].Evidence)
			}
		})
	}
}

func TestMissingEnvFileAcceptsSampleNames(t *testing.T) {
	rep := project.Report{
		Present:        map[string]bool{".env.sample": true},
		EnvExample:     &env.File{Keys: []string{"A"}},
		EnvExampleFile: ".env.sample",
	}
	got := missingEnvFile(rep)
	wantOne(t, got, "ENV-001", SeverityWarning, "")
	if !strings.Contains(got[0].Evidence, ".env.sample") {
		t.Errorf("Evidence = %q, want the sample file named", got[0].Evidence)
	}
}

func TestEnvFileNotIgnored(t *testing.T) {
	repo := func(patterns ...string) project.Report {
		return project.Report{
			Present:     map[string]bool{".env": true, ".git": true, ".gitignore": true},
			IgnoreRules: ignoreRules(patterns),
		}
	}
	cases := []struct {
		name string
		rep  project.Report
		want bool
	}{
		{"exact .env", repo(".env"), false},
		{"glob covering .env", repo("*.env"), false},
		{"anchored .env", repo("/.env"), false},
		{"any depth .env", repo("**/.env"), false},
		{"unrelated pattern", repo("node_modules"), true},
		{"a different dotenv file", repo(".env.local"), true},
		{"negation re-includes .env", repo(".env", "!.env"), true},
		{"directory-only pattern", repo(".env/"), true},
		{"no .gitignore at all", project.Report{Present: map[string]bool{".env": true, ".git": true}}, true},
		{"not a Git repository", project.Report{Present: map[string]bool{".env": true, ".gitignore": true}}, false},
		{"no .env file", project.Report{Present: map[string]bool{".git": true, ".gitignore": true}}, false},
		{"ignore file unreadable", project.Report{
			Present:          map[string]bool{".env": true, ".git": true},
			IgnoreIncomplete: true,
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := envFileNotIgnored(tc.rep)
			if tc.want {
				// No fix: editing .gitignore is a file change DevDoctor
				// never makes for the user.
				wantOne(t, got, "ENV-005", SeverityWarning, "")
			} else {
				wantNone(t, got)
			}
		})
	}
}

// gitRepo builds a report for a Git working tree with the given ignore
// patterns, which is the evidence SEC-002 and SEC-003 read.
func gitRepo(present []string, patterns ...string) project.Report {
	m := map[string]bool{".git": true, ".gitignore": true}
	for _, p := range present {
		m[p] = true
	}
	return project.Report{Present: m, IgnoreRules: ignoreRules(patterns)}
}

// ignoreRules wraps plain patterns as rules from the scanned directory, which
// is what a fixture written from the project root means.
func ignoreRules(patterns []string) []project.IgnoreRule {
	rules := make([]project.IgnoreRule, 0, len(patterns))
	for _, pattern := range patterns {
		rules = append(rules, project.IgnoreRule{Pattern: pattern})
	}
	return rules
}

func TestSecExampleCredentials(t *testing.T) {
	cases := []struct {
		name    string
		example *env.File
		want    bool
		wantTxt string
	}{
		{"no example file", nil, false, ""},
		{"keys without values", &env.File{Keys: []string{"API_KEY"}}, false, ""},
		{
			name:    "credential-shaped name with a value",
			example: &env.File{Keys: []string{"API_KEY"}, Populated: []string{"API_KEY"}},
			want:    true,
			wantTxt: "API_KEY",
		},
		{
			name:    "value for an ordinary name is not a credential",
			example: &env.File{Keys: []string{"PORT"}, Populated: []string{"PORT"}},
			want:    false,
		},
		{
			name:    "_KEY suffix counts",
			example: &env.File{Populated: []string{"SIGNING_KEY"}},
			want:    true,
			wantTxt: "SIGNING_KEY",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := envExampleHasValues(envReport(nil, tc.example))
			if !tc.want {
				wantNone(t, got)
				return
			}
			// No fix: replacing values is a file edit plus rotation at the
			// provider, neither of which DevDoctor performs.
			wantOne(t, got, "SEC-001", SeverityWarning, "")
			if !strings.Contains(got[0].Evidence, tc.wantTxt) {
				t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, tc.wantTxt)
			}
		})
	}
}

func TestSecKeyMaterialAtRoot(t *testing.T) {
	// keyRepo is gitRepo plus the scanner's key-file evidence.
	keyRepo := func(files []string, patterns ...string) project.Report {
		rep := gitRepo(nil, patterns...)
		rep.KeyFiles = files
		for _, f := range files {
			rep.Present[f] = true
		}
		return rep
	}
	cases := []struct {
		name string
		rep  project.Report
		want bool
	}{
		{"unignored key", keyRepo([]string{"id_rsa"}, "node_modules"), true},
		{"ignored key", keyRepo([]string{"id_rsa"}, "id_rsa"), false},
		{"glob ignores the key", keyRepo([]string{"server.pem"}, "*.pem"), false},
		{"not a Git repository", project.Report{Present: map[string]bool{}, KeyFiles: []string{"id_rsa"}}, false},
		{"no key-shaped files", gitRepo(nil, "node_modules"), false},
		{
			name: "ignore file unreadable",
			rep: project.Report{
				Present:          map[string]bool{".git": true, ".gitignore": true, "id_rsa": true},
				KeyFiles:         []string{"id_rsa"},
				IgnoreIncomplete: true,
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := keyMaterialAtRoot(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			wantOne(t, got, "SEC-002", SeverityWarning, "")
			if !strings.Contains(got[0].Evidence, "id_rsa") {
				t.Errorf("Evidence = %q, want the file name", got[0].Evidence)
			}
		})
	}
}

func TestSecLocalEnvFilesNotIgnored(t *testing.T) {
	cases := []struct {
		name    string
		rep     project.Report
		want    bool
		wantTxt string
	}{
		{"unignored local env", gitRepo([]string{".env.local"}, "node_modules"), true, ".env.local"},
		{"ignored by glob", gitRepo([]string{".env.local"}, ".env*"), false, ""},
		{"ignored exactly", gitRepo([]string{".env.production"}, ".env.production"), false, ""},
		{"the example file is meant to be shared", gitRepo([]string{".env.example"}, "node_modules"), false, ""},
		{"not a Git repository", project.Report{Present: map[string]bool{".env.local": true}}, false, ""},
		{
			name: "ignore file unreadable",
			rep: project.Report{
				Present:          map[string]bool{".git": true, ".env.local": true},
				IgnoreIncomplete: true,
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := localEnvFilesNotIgnored(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			wantOne(t, got, "SEC-003", SeverityWarning, "")
			if !strings.Contains(got[0].Evidence, tc.wantTxt) {
				t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, tc.wantTxt)
			}
		})
	}
}

func TestSecLocalEnvFilesGroupsNames(t *testing.T) {
	rep := gitRepo([]string{".env.local", ".env.production"}, "node_modules")
	got := localEnvFilesNotIgnored(rep)
	wantOne(t, got, "SEC-003", SeverityWarning, "")
	for _, name := range []string{".env.local", ".env.production"} {
		if !strings.Contains(got[0].Evidence, name) {
			t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, name)
		}
	}
}

func TestSecMissingDependencyAudit(t *testing.T) {
	pkg := func(scripts, deps []string) project.Report {
		return project.Report{
			Present: map[string]bool{"package.json": true},
			Package: &project.PackageManifest{Scripts: scripts, Dependencies: deps},
		}
	}
	cases := []struct {
		name string
		rep  project.Report
		want bool
		fix  string
	}{
		{"audit script declared", pkg([]string{"audit"}, []string{"react"}), false, ""},
		{"audit tool declared", pkg(nil, []string{"audit-ci"}), false, ""},
		{"no audit, no lockfile", pkg(nil, []string{"react"}), true, ""},
		{
			name: "one lockfile names the command",
			rep: project.Report{
				Present: map[string]bool{"package.json": true, "package-lock.json": true},
				Package: &project.PackageManifest{},
			},
			want: true,
			fix:  "npm audit",
		},
		{"no manifest", project.Report{}, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := missingDependencyAudit(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			// Info: an audit in CI leaves nothing to fix in the project.
			wantOne(t, got, "SEC-004", SeverityInfo, tc.fix)
		})
	}
}

func TestRunAppliesRulesInOrder(t *testing.T) {
	// Fires all the Phase 4 rules; output order must be rule order.
	rep := report("package.json", "requirements.txt")
	got := Run(rep, DefaultRules())
	ids := make([]string, 0, len(got))
	for _, d := range got {
		ids = append(ids, d.ID)
	}
	if want := "DEP-001,PY-001,GIT-001"; strings.Join(ids, ",") != want {
		t.Errorf("order = %v, want %s", ids, want)
	}
}

func TestRunAppliesEnvRulesInOrder(t *testing.T) {
	rep := envReport(
		&env.File{Keys: []string{"A"}, Empty: []string{"A"}, Malformed: []int{9}},
		&env.File{Keys: []string{"A", "B"}},
	)
	got := Run(rep, DefaultRules())
	ids := make([]string, 0, len(got))
	for _, d := range got {
		ids = append(ids, d.ID)
	}
	want := "ENV-002,ENV-003,ENV-004"
	if strings.Join(ids, ",") != want {
		t.Errorf("order = %v, want %s", ids, want)
	}
}

func TestRunOnZeroReportFindsNothing(t *testing.T) {
	// A zero Report has a nil Present map and nil Env files; reading
	// them must not panic and no rule may fire without evidence.
	got := Run(project.Report{}, DefaultRules())
	wantNone(t, got)
}
