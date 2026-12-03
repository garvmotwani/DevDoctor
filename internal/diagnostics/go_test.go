package diagnostics

import (
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/project"
)

// goReport builds a report carrying only the evidence the Go rules read.
func goReport(installed, declared string, files int, modPresent bool) project.Report {
	rep := project.Report{Present: map[string]bool{}, GoVersion: installed, GoFiles: files}
	if modPresent {
		rep.Present["go.mod"] = true
		rep.GoModule = &project.GoModule{Module: "example.com/demo", Version: declared}
	}
	return rep
}

func TestGoToolchainOlderThanModule(t *testing.T) {
	cases := []struct {
		name     string
		rep      project.Report
		want     bool
		evidence string
	}{
		{
			name:     "older installed toolchain",
			rep:      goReport("1.20.5", "1.22", 1, true),
			want:     true,
			evidence: "1.20.5",
		},
		{
			name: "equal versions",
			rep:  goReport("1.22.0", "1.22", 1, true),
			want: false,
		},
		{
			name: "newer installed toolchain",
			rep:  goReport("1.27.0", "1.22", 1, true),
			want: false,
		},
		{
			name: "newer minor only",
			rep:  goReport("1.23.1", "1.22.9", 1, true),
			want: false,
		},
		{
			name: "no go directive",
			rep:  goReport("1.20.0", "", 1, true),
			want: false,
		},
		{
			name: "installed Go unknown",
			rep:  goReport("", "1.22", 1, true),
			want: false,
		},
		{
			name: "no go.mod at all",
			rep:  goReport("1.20.0", "", 1, false),
			want: false,
		},
		{
			name: "release candidate directive is not evaluated",
			rep:  goReport("1.20.0", "1.24rc1", 1, true),
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := goToolchainOlderThanModule(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			wantOne(t, got, "GO-001", SeverityWarning, "")
			if !strings.Contains(got[0].Evidence, tc.evidence) {
				t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, tc.evidence)
			}
		})
	}
}

func TestGoSourcesWithoutModule(t *testing.T) {
	cases := []struct {
		name    string
		rep     project.Report
		want    bool
		wantTxt string
	}{
		{
			name:    "one loose file",
			rep:     goReport("1.27.0", "", 1, false),
			want:    true,
			wantTxt: "1 top-level .go file",
		},
		{
			name:    "several loose files",
			rep:     goReport("1.27.0", "", 3, false),
			want:    true,
			wantTxt: "3 top-level .go files",
		},
		{
			name: "go.mod present",
			rep:  goReport("1.27.0", "1.22", 2, true),
			want: false,
		},
		{
			name: "no Go files",
			rep:  goReport("1.27.0", "", 0, false),
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := goSourcesWithoutModule(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			wantOne(t, got, "GO-002", SeverityInfo, "")
			if !strings.Contains(got[0].Evidence, tc.wantTxt) {
				t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, tc.wantTxt)
			}
		})
	}
}

func TestGoModuleWithoutSum(t *testing.T) {
	// goSumReport is a module that requires at least one dependency, unless
	// requires is false; extra paths are added to Present.
	goSumReport := func(requires bool, extra ...string) project.Report {
		rep := project.Report{
			Present:  map[string]bool{"go.mod": true},
			GoModule: &project.GoModule{Module: "example.com/demo", Version: "1.22", Requires: requires},
		}
		for _, p := range extra {
			rep.Present[p] = true
		}
		return rep
	}
	cases := []struct {
		name string
		rep  project.Report
		want bool
	}{
		{"requires without go.sum", goSumReport(true), true},
		{"requires with go.sum", goSumReport(true, "go.sum"), false},
		// A vendored module builds from vendor/modules.txt and never
		// consults go.sum, so calling it incomplete would be wrong.
		{"vendored module without go.sum", goSumReport(true, "vendor"), false},
		{"no requirements", goSumReport(false), false},
		{"no go.mod", project.Report{Present: map[string]bool{}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := goModuleWithoutSum(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			wantOne(t, got, "GO-003", SeverityWarning, "go mod tidy")
		})
	}
}

func TestParseGoVersion(t *testing.T) {
	cases := []struct {
		in   string
		want goVersion
		ok   bool
	}{
		{"1.22", goVersion{major: 1, minor: 22}, true},
		{"1.22.3", goVersion{major: 1, minor: 22, patch: 3}, true},
		{"1.27.0", goVersion{major: 1, minor: 27}, true},
		{"", goVersion{}, false},
		{"1.24rc1", goVersion{}, false},
		{"1.2.3.4", goVersion{}, false},
		{"1..3", goVersion{}, false},
		{"go1.22", goVersion{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := parseGoVersion(tc.in)
			if tc.ok != (err == nil) {
				t.Fatalf("parseGoVersion(%q) error = %v, want ok=%v", tc.in, err, tc.ok)
			}
			if tc.ok && got != tc.want {
				t.Errorf("parseGoVersion(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}
