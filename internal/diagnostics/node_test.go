package diagnostics

import (
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/project"
)

// pkgReport builds the evidence the Node.js rules read: a parsed manifest and
// optionally an installed Node.js version found by the tool check.
func pkgReport(nodeVersion string, manifest project.PackageManifest) project.Report {
	rep := report("package.json")
	rep.Package = &manifest
	rep.NodeVersion = nodeVersion
	return rep
}

func TestMissingRunnableScripts(t *testing.T) {
	cases := []struct {
		name    string
		scripts []string
		want    bool
	}{
		{"dev script", []string{"dev"}, false},
		{"start script", []string{"start"}, false},
		{"build script", []string{"build"}, false},
		{"test script", []string{"test"}, false},
		{"only unrelated scripts", []string{"format", "lint"}, true},
		{"no scripts at all", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := missingRunnableScripts(pkgReport("", project.PackageManifest{Scripts: tc.scripts}))
			if !tc.want {
				wantNone(t, got)
				return
			}
			// Warning without a fix: the entry point is the project's choice.
			wantOne(t, got, "SCRIPT-001", SeverityWarning, "")
		})
	}

	t.Run("no parsed manifest is quiet", func(t *testing.T) {
		wantNone(t, missingRunnableScripts(report("package.json")))
	})

	t.Run("evidence names scripts only", func(t *testing.T) {
		got := missingRunnableScripts(pkgReport("", project.PackageManifest{Scripts: []string{"format", "lint"}}))
		if len(got) != 1 {
			t.Fatalf("got %d diagnostics, want 1", len(got))
		}
		if !strings.Contains(got[0].Evidence, "format, lint") {
			t.Errorf("Evidence = %q, want the declared script names", got[0].Evidence)
		}
	})
}

func TestBuildWithoutTest(t *testing.T) {
	cases := []struct {
		name    string
		scripts []string
		want    bool
	}{
		{"build without test", []string{"build"}, true},
		{"build and test", []string{"build", "test"}, false},
		{"test without build", []string{"test"}, false},
		{"dev only", []string{"dev"}, false},
		{"no scripts at all", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildWithoutTest(pkgReport("", project.PackageManifest{Scripts: tc.scripts}))
			if !tc.want {
				wantNone(t, got)
				return
			}
			// Information, not a problem: tests may live outside package.json.
			wantOne(t, got, "SCRIPT-002", SeverityInfo, "")
		})
	}

	t.Run("no parsed manifest is quiet", func(t *testing.T) {
		wantNone(t, buildWithoutTest(report("package.json")))
	})
}

func TestNodeVersionMismatch(t *testing.T) {
	cases := []struct {
		name      string
		engine    string
		installed string
		want      bool
	}{
		{"minimum satisfied", ">=20", "20.11.0", false},
		{"below minimum", ">=20", "18.19.1", true},
		{"inside a bounded range", ">=20 <23", "22.4.0", false},
		{"at the excluded upper bound", ">=20 <23", "23.0.0", true},
		{"below a bounded range", ">=20 <23", "19.9.9", true},
		{"caret satisfied", "^20.0.0", "20.5.1", false},
		{"caret above the major", "^20.0.0", "21.0.0", true},
		{"tilde satisfied", "~20.11.0", "20.11.7", false},
		{"tilde into the next minor", "~20.11.0", "20.12.0", true},
		{"exact major satisfied", "20", "20.0.0", false},
		{"exact major mismatch", "20", "21.0.0", true},
		{"exact version satisfied", "20.11.0", "20.11.0", false},
		{"exact version patch mismatch", "20.11.0", "20.11.1", true},
		{"prerelease compares by numbers", ">=20", "v21.0.0-rc.1", false},
		{"no node installed", ">=20", "", false},
		{"unreadable node version", ">=20", "not-a-version", false},
		{"no declared engine", "", "18.0.0", false},
		{"unsupported range is not a mismatch", ">=20 || >=22", "18.0.0", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := nodeVersionMismatch(pkgReport(tc.installed, project.PackageManifest{NodeEngine: tc.engine}))
			if !tc.want {
				wantNone(t, got)
				return
			}
			wantOne(t, got, "NODE-001", SeverityWarning, "")
			// Both sides of the comparison must be visible evidence.
			for _, want := range []string{tc.engine, tc.installed} {
				if !strings.Contains(got[0].Evidence, want) {
					t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, want)
				}
			}
		})
	}
}

func TestUnsupportedNodeRange(t *testing.T) {
	cases := []struct {
		name   string
		engine string
		want   bool
	}{
		{"at least", ">=20", false},
		{"caret", "^20.0.0", false},
		{"tilde", "~20.11.0", false},
		{"bounded", ">=20 <23", false},
		{"or ranges", ">=20 || >=22", true},
		{"wildcard", "20.x", true},
		{"tag", "latest", true},
		{"dangling operator", ">=", true},
		{"no declared engine", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := unsupportedNodeRange(pkgReport("20.11.0", project.PackageManifest{NodeEngine: tc.engine}))
			if !tc.want {
				wantNone(t, got)
				return
			}
			// Low severity: an unsupported shape is not a broken project.
			wantOne(t, got, "NODE-002", SeverityInfo, "")
		})
	}

	t.Run("no parsed manifest is quiet", func(t *testing.T) {
		wantNone(t, unsupportedNodeRange(report("package.json")))
	})
}

// TestNewNodeRulesKeepDefaultOrder pins where the new rules sit so terminal,
// JSON and dashboard output keep a single, predictable order.
func TestNewNodeRulesKeepDefaultOrder(t *testing.T) {
	rep := pkgReport("18.19.1", project.PackageManifest{
		NodeEngine: ">=20",
		Scripts:    []string{"build"},
	})
	got := Run(rep, DefaultRules())
	ids := make([]string, 0, len(got))
	for _, d := range got {
		ids = append(ids, d.ID)
	}
	if want := "NODE-001,SCRIPT-002,DEP-001,GIT-001,SEC-004"; strings.Join(ids, ",") != want {
		t.Errorf("order = %v, want %s", ids, want)
	}
}
