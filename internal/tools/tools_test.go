package tools

import (
	"strings"
	"testing"
	"time"
)

// TestPythonToolOnWindowsTriesTheLauncher covers the reason the fallback list
// exists: on Windows the conventional "python" name can resolve to the
// Microsoft Store placeholder, while "py -3" reaches the real interpreter.
func TestPythonToolOnWindowsTriesTheLauncher(t *testing.T) {
	tool := pythonToolFor("windows")
	if tool.Command != "python" {
		t.Errorf("Command = %q, want the conventional name tried first", tool.Command)
	}
	launcher := false
	commands := make([]string, 0, len(tool.Fallbacks))
	for _, f := range tool.Fallbacks {
		commands = append(commands, f.Command)
		if f.Command != "py" {
			continue
		}
		if strings.Join(f.VersionArgs, " ") != "-3 --version" {
			t.Errorf("py VersionArgs = %v, want [-3 --version]", f.VersionArgs)
		}
		launcher = true
	}
	if !launcher {
		t.Errorf("Fallbacks = %v, want one naming the py launcher", commands)
	}
}

// TestPythonToolOffWindowsHasNoFallbacks keeps the other platforms exactly as
// they were: the conventional command is the whole list.
func TestPythonToolOffWindowsHasNoFallbacks(t *testing.T) {
	for _, goos := range []string{"linux", "darwin"} {
		if got := pythonToolFor(goos).Fallbacks; len(got) != 0 {
			t.Errorf("pythonToolFor(%q).Fallbacks = %v, want none", goos, got)
		}
	}
}

// TestCheckUsesFallbackWhenPrimaryIsMissing exercises the real lookup path: a
// command that cannot exist falls through to one that does.
func TestCheckUsesFallbackWhenPrimaryIsMissing(t *testing.T) {
	tool := Tool{
		Name:           "Go",
		Command:        "devdoctor-no-such-command",
		VersionArgs:    []string{"version"},
		VersionPattern: `go version go(\S+)`,
		Fallbacks:      []Invocation{{Command: "go", VersionArgs: []string{"version"}}},
	}
	res := Check(tool, 10*time.Second)
	if res.Status != StatusOK {
		t.Fatalf("Status = %v (%v), want OK via the fallback", res.Status, res.Err)
	}
	if res.Version == "" || res.Path == "" {
		t.Errorf("Version = %q, Path = %q, want both read from the fallback", res.Version, res.Path)
	}
}

// TestCheckReportsNotFoundWithoutAnyCandidate is the other half of the contract:
// when nothing resolves, the tool is missing rather than broken.
func TestCheckReportsNotFoundWithoutAnyCandidate(t *testing.T) {
	tool := Tool{
		Name:           "Nothing",
		Command:        "devdoctor-no-such-command",
		VersionPattern: `(.*)`,
		Fallbacks:      []Invocation{{Command: "devdoctor-no-such-command-either"}},
	}
	if res := Check(tool, 5*time.Second); res.Status != StatusNotFound {
		t.Fatalf("Status = %v, want not found", res.Status)
	}
}

func TestExtractVersion(t *testing.T) {
	cases := []struct {
		pattern, output, want string
	}{
		{`Python (\d[\w.+-]*)`, "Python 3.12.1\n", "3.12.1"},
		{`go version go(\S+)`, "go version go1.27.0 windows/amd64\n", "1.27.0"},
		// A placeholder's message carries no version, which is what lets the
		// Windows fallback take over.
		{`Python (\d[\w.+-]*)`, "Python was not found; run without arguments to install from the Microsoft Store.", ""},
	}
	for _, tc := range cases {
		if got := extractVersion(tc.pattern, tc.output); got != tc.want {
			t.Errorf("extractVersion(%q, %q) = %q, want %q", tc.pattern, tc.output, got, tc.want)
		}
	}
}
