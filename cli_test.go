package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/process"
	"github.com/garvmotwani/DevDoctor/internal/tools"
)

// stubTools keeps tests hermetic: no version commands are executed.
func stubTools(t *testing.T) {
	t.Helper()
	original := checkTools
	checkTools = func([]tools.Tool) []tools.Result { return nil }
	t.Cleanup(func() { checkTools = original })
}

// stubPorts does the same for socket inspection, so tests do not depend
// on which ports are busy on the machine running them.
func stubPorts(t *testing.T) {
	t.Helper()
	original := checkPorts
	checkPorts = func() process.Snapshot { return process.Snapshot{Ports: []process.Listener{}} }
	t.Cleanup(func() { checkPorts = original })
}

func TestParseArgs(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		want    options
		wantErr bool
	}{
		{name: "no arguments scans here", args: nil, want: options{}},
		{name: "json only", args: []string{"--json"}, want: options{format: formatJSON}},
		{name: "single dash json", args: []string{"-json"}, want: options{format: formatJSON}},
		{name: "format json", args: []string{"--format", "json"}, want: options{format: formatJSON}},
		{name: "format github as one argument", args: []string{"--format=github"}, want: options{format: formatGitHub}},
		{name: "format text", args: []string{"--format=text"}, want: options{format: formatText}},
		{name: "fail-on error", args: []string{"--fail-on", "error"}, want: options{failOn: failOnError}},
		{name: "fail-on none as one argument", args: []string{"--fail-on=none"}, want: options{failOn: failOnNone}},
		{name: "unknown format", args: []string{"--format", "yaml"}, wantErr: true},
		{name: "conflicting formats", args: []string{"--json", "--format=github"}, wantErr: true},
		{name: "unknown fail-on", args: []string{"--fail-on=never"}, wantErr: true},
		{name: "format without a value", args: []string{"--format"}, wantErr: true},
		{name: "format serve is rejected", args: []string{"serve", "--format=json"}, wantErr: true},
		{name: "fail-on serve is rejected", args: []string{"serve", "--fail-on=none"}, wantErr: true},
		{name: "scan alone", args: []string{"scan"}, want: options{}},
		{name: "scan with directory", args: []string{"scan", "./some-project"}, want: options{dir: "./some-project"}},
		{name: "scan with flag before dir", args: []string{"scan", "--json", "./p"}, want: options{format: formatJSON, dir: "./p"}},
		{name: "flag before subcommand", args: []string{"--json", "scan", "./p"}, want: options{format: formatJSON, dir: "./p"}},
		{name: "serve with directory", args: []string{"serve", "./p"}, want: options{serve: true, dir: "./p"}},
		{name: "help long", args: []string{"--help"}, want: options{help: true}},
		{name: "help short", args: []string{"-h"}, want: options{help: true}},
		{name: "help subcommand", args: []string{"help"}, want: options{help: true}},
		{name: "version long", args: []string{"--version"}, want: options{version: true}},
		{name: "version single dash", args: []string{"-version"}, want: options{version: true}},
		{name: "unknown command", args: []string{"build"}, wantErr: true},
		{name: "unknown command with json", args: []string{"--json", "doctor"}, wantErr: true},
		{name: "too many arguments", args: []string{"scan", "a", "b"}, wantErr: true},
		{name: "unknown flag", args: []string{"--verbose"}, wantErr: true},
		{name: "explain flag", args: []string{"--explain"}, want: options{explain: true}},
		{name: "explain with scan and dir", args: []string{"scan", "--explain", "./p"}, want: options{explain: true, dir: "./p"}},
		{name: "json serve is rejected", args: []string{"serve", "--json"}, wantErr: true},
		{name: "explain serve is rejected", args: []string{"serve", "--explain"}, wantErr: true},
		{name: "bare dash", args: []string{"-"}, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseArgs(tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseArgs(%q) = %+v, want error", tc.args, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseArgs(%q) returned unexpected error: %v", tc.args, err)
			}
			if got != tc.want {
				t.Errorf("parseArgs(%q) = %+v, want %+v", tc.args, got, tc.want)
			}
		})
	}
}

func TestResolveRoot(t *testing.T) {
	t.Run("empty means current directory", func(t *testing.T) {
		wd, err := os.Getwd()
		if err != nil {
			t.Fatalf("Getwd: %v", err)
		}
		got, err := resolveRoot("")
		if err != nil {
			t.Fatalf("resolveRoot(\"\") error: %v", err)
		}
		if got != wd {
			t.Errorf("resolveRoot(\"\") = %q, want %q", got, wd)
		}
	})

	t.Run("relative path becomes absolute", func(t *testing.T) {
		dir := t.TempDir()
		got, err := resolveRoot(dir)
		if err != nil {
			t.Fatalf("resolveRoot(%q) error: %v", dir, err)
		}
		if !filepath.IsAbs(got) {
			t.Errorf("resolveRoot(%q) = %q, want an absolute path", dir, got)
		}
		if filepath.Clean(got) != filepath.Clean(dir) {
			t.Errorf("resolveRoot(%q) = %q, want the same directory", dir, got)
		}
	})

	t.Run("missing path is an error", func(t *testing.T) {
		if _, err := resolveRoot(filepath.Join(t.TempDir(), "does-not-exist")); err == nil {
			t.Error("resolveRoot on a missing path returned no error")
		}
	})

	t.Run("file is not a directory", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "file.txt")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if _, err := resolveRoot(file); err == nil {
			t.Error("resolveRoot on a file returned no error")
		}
	})
}

// writeFixture creates a throwaway project directory from name -> content.
// A content of "" creates an empty file; a trailing "/" creates a directory.
func writeFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatalf("MkdirAll %s: %v", path, err)
			}
			continue
		}
		if parent := filepath.Dir(path); parent != dir {
			if err := os.MkdirAll(parent, 0o700); err != nil {
				t.Fatalf("MkdirAll %s: %v", parent, err)
			}
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFile %s: %v", path, err)
		}
	}
	return dir
}

func TestRunExitCodes(t *testing.T) {
	stubTools(t)
	stubPorts(t)

	// .gitignore covers .env and the installed directories: ENV-005 warns
	// when a repository holds a .env that Git is not told to ignore, and
	// GIT-002 warns about an unignored node_modules or virtual environment,
	// so a fixture without those patterns would not be clean.
	clean := writeFixture(t, map[string]string{
		".git/":            "",
		".gitignore":       ".env\nnode_modules/\n.venv/\n",
		"package.json":     `{"scripts":{"dev":"node index.js"},"dependencies":{}}`,
		"node_modules/":    "",
		".env":             "PORT=3000\n",
		".env.example":     "PORT=\n",
		"requirements.txt": "",
		".venv/":           "",
	})
	warning := writeFixture(t, map[string]string{
		"package.json": `{"dependencies":{"express":"4"}}`,
	})
	infoOnly := writeFixture(t, map[string]string{
		"requirements.txt": "flask\n",
	})
	filePath := filepath.Join(infoOnly, "requirements.txt")

	cases := []struct {
		name       string
		args       []string
		wantCode   int
		wantStderr string // substring the error output must contain
		wantUsage  bool   // usage errors also print the usage text
	}{
		{name: "clean project exits 0", args: []string{"scan", clean}, wantCode: exitOK},
		{name: "information only exits 0", args: []string{"scan", infoOnly}, wantCode: exitOK},
		{name: "warning exits 1", args: []string{"scan", warning}, wantCode: exitProblems},
		{name: "warning in json exits 1", args: []string{"scan", "--json", warning}, wantCode: exitProblems},
		{name: "unknown command exits 2", args: []string{"do-things"}, wantCode: exitFailure, wantStderr: "unknown command", wantUsage: true},
		{name: "too many arguments exits 2", args: []string{"scan", "a", "b"}, wantCode: exitFailure, wantStderr: "too many arguments", wantUsage: true},
		{name: "unknown flag exits 2", args: []string{"--nope"}, wantCode: exitFailure, wantStderr: "unknown flag", wantUsage: true},
		{name: "missing path exits 2", args: []string{"scan", filepath.Join(clean, "nope")}, wantCode: exitFailure, wantStderr: "does not exist"},
		{name: "file path exits 2", args: []string{"scan", filePath}, wantCode: exitFailure, wantStderr: "not a directory"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tc.args, &stdout, &stderr)
			if code != tc.wantCode {
				t.Errorf("run(%q) exit code = %d, want %d (stderr: %s)", tc.args, code, tc.wantCode, stderr.String())
			}
			if tc.wantStderr != "" && !strings.Contains(stderr.String(), tc.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tc.wantStderr)
			}
			if strings.Contains(stderr.String(), "Usage:") != tc.wantUsage {
				t.Errorf("stderr usage text present = %v, want %v (stderr: %q)",
					strings.Contains(stderr.String(), "Usage:"), tc.wantUsage, stderr.String())
			}
		})
	}
}

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--help"}, &stdout, &stderr); code != exitOK {
		t.Errorf("--help exit code = %d, want %d", code, exitOK)
	}
	for _, want := range []string{"Usage:", "devdoctor scan", "--json", "--explain", "Exit codes:"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help output missing %q:\n%s", want, stdout.String())
		}
	}
}

func TestRunVersion(t *testing.T) {
	stubTools(t)
	stubPorts(t)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"--version"}, &stdout, &stderr); code != exitOK {
		t.Errorf("--version exit code = %d, want %d", code, exitOK)
	}
	if want := "DevDoctor v" + Version + "\n"; stdout.String() != want {
		t.Errorf("--version output = %q, want %q", stdout.String(), want)
	}
	if stderr.Len() != 0 {
		t.Errorf("--version wrote to stderr: %q", stderr.String())
	}
}

// TestRunVersionNeedsNoScan keeps the flag cheap: it answers before the
// directory is resolved, so it works from a path that does not exist.
func TestRunVersionNeedsNoScan(t *testing.T) {
	original := checkTools
	checkTools = func([]tools.Tool) []tools.Result {
		t.Error("--version should not run tool checks")
		return nil
	}
	t.Cleanup(func() { checkTools = original })

	var stdout, stderr bytes.Buffer
	if code := run([]string{"--version", "scan", filepath.Join(t.TempDir(), "gone")}, &stdout, &stderr); code != exitOK {
		t.Errorf("exit code = %d, want %d (stderr: %s)", code, exitOK, stderr.String())
	}
	if !strings.Contains(stdout.String(), Version) {
		t.Errorf("output = %q, want the version", stdout.String())
	}
}

// TestRunExplainAddsRuleReasoning covers the flag's whole effect: the same
// report, plus each rule's own account of how it decided.
func TestRunExplainAddsRuleReasoning(t *testing.T) {
	stubTools(t)
	stubPorts(t)
	dir := writeFixture(t, map[string]string{"requirements.txt": "flask\n"})

	var plain bytes.Buffer
	if code := run([]string{"scan", dir}, &plain, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("plain scan exit code = %d", code)
	}
	if strings.Contains(plain.String(), "How this was decided:") {
		t.Errorf("the default report should stay short:\n%s", plain.String())
	}

	var explained bytes.Buffer
	if code := run([]string{"scan", "--explain", dir}, &explained, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("explained scan exit code = %d", code)
	}
	out := explained.String()
	if !strings.Contains(out, "How this was decided:") {
		t.Errorf("--explain should label the explanation:\n%s", out)
	}
	if !strings.Contains(out, "looks for the directory names .venv and venv") {
		t.Errorf("--explain should print the rule's explanation:\n%s", out)
	}
	// This fixture fires PY-001 and GIT-001; the flag is a property of the
	// report, not of the exit code, so every diagnostic explains itself.
	if got := strings.Count(out, "How this was decided:"); got != 2 {
		t.Errorf("explanation blocks = %d, want 2 (PY-001 and GIT-001):\n%s", got, out)
	}
}

// TestRunSuppressesRules covers the escape hatch end to end: a listed rule
// disappears from the diagnosis and from the exit code, and the report says it
// was left out rather than pretending the finding never existed.
func TestRunSuppressesRules(t *testing.T) {
	stubTools(t)
	stubPorts(t)
	dir := writeFixture(t, map[string]string{
		"requirements.txt": "flask\n",
		".devdoctorignore": "# GIT-001 is tracked in a private tracker\nGIT-001\n",
	})

	var stdout, stderr bytes.Buffer
	if code := run([]string{"scan", dir}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, want %d (stderr: %s)", code, exitOK, stderr.String())
	}
	out := stdout.String()
	if strings.Contains(out, "GIT-001 (info)") {
		t.Errorf("the suppressed rule should not appear as a diagnostic:\n%s", out)
	}
	if !strings.Contains(out, "PY-001 (info)") {
		t.Errorf("unrelated rules must survive suppression:\n%s", out)
	}
	if want := "Suppressed by .devdoctorignore: GIT-001."; !strings.Contains(out, want) {
		t.Errorf("output missing %q:\n%s", want, out)
	}

	var jsonOut bytes.Buffer
	if code := run([]string{"scan", "--json", dir}, &jsonOut, &stderr); code != exitOK {
		t.Fatalf("json exit code = %d, want %d", code, exitOK)
	}
	if !strings.Contains(jsonOut.String(), `"GIT-001"`) {
		t.Errorf("JSON should name the suppressed rule:\n%s", jsonOut.String())
	}
}

func TestRunSelectsDirectory(t *testing.T) {
	stubTools(t)
	stubPorts(t)
	dir := writeFixture(t, map[string]string{"requirements.txt": "flask\n"})

	var stdout, stderr bytes.Buffer
	if code := run([]string{"scan", dir}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Scanning: "+dir) {
		t.Errorf("output should name the scanned directory %q:\n%s", dir, stdout.String())
	}
	if !strings.Contains(stdout.String(), "Python project") {
		t.Errorf("output should describe the scanned project:\n%s", stdout.String())
	}
}
