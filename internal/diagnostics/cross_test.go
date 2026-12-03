package diagnostics

import (
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/process"
	"github.com/garvmotwani/DevDoctor/internal/project"
)

// depReport builds a project report that declares exactly these dependencies.
func depReport(deps ...string) project.Report {
	return project.Report{Package: &project.PackageManifest{Dependencies: deps}}
}

// snap builds a machine snapshot with the given listening ports. A non-empty
// note means the inspection itself was limited.
func snap(note string, ports ...int) process.Snapshot {
	listeners := make([]process.Listener, 0, len(ports))
	for _, p := range ports {
		listeners = append(listeners, process.Listener{Port: p, Protocol: "tcp"})
	}
	return process.Snapshot{Ports: listeners, Note: note}
}

func TestDeclaredDatabaseNotListening(t *testing.T) {
	cases := []struct {
		name string
		rep  project.Report
		s    process.Snapshot
		want int
		txt  string
	}{
		{
			name: "postgres declared, port idle",
			rep:  depReport("pg"),
			s:    snap("", 3000),
			want: 1,
			txt:  "5432",
		},
		{
			name: "postgres declared and listening",
			rep:  depReport("pg"),
			s:    snap("", 5432),
			want: 0,
		},
		{
			name: "no database client declared",
			rep:  depReport("express", "react"),
			s:    snap("", 3000),
			want: 0,
		},
		{
			name: "two clients, two idle ports",
			rep:  depReport("pg", "redis"),
			s:    snap("", 3000),
			want: 2,
		},
		{
			name: "inspection limited means no claim about absence",
			rep:  depReport("pg"),
			s:    snap("Listening ports could not be read on this system.", 0),
			want: 0,
		},
		{
			name: "a similar name is not the client",
			rep:  depReport("pg-format", "ioredis-mock"),
			s:    snap("", 3000),
			want: 0,
		},
		{
			name: "no parsed manifest",
			rep:  project.Report{},
			s:    snap("", 3000),
			want: 0,
		},
		{
			name: "python postgres client declared, port idle",
			rep:  project.Report{PythonDependencies: []string{"psycopg2"}},
			s:    snap("", 3000),
			want: 1,
			txt:  "Python dependency files",
		},
		{
			name: "python mysql client declared, port idle",
			rep:  project.Report{PythonDependencies: []string{"pymysql"}},
			s:    snap("", 3000),
			want: 1,
			txt:  "3306",
		},
		{
			name: "python client and its listener",
			rep:  project.Report{PythonDependencies: []string{"psycopg2"}},
			s:    snap("", 5432),
			want: 0,
		},
		{
			name: "python project without a database client",
			rep:  project.Report{PythonDependencies: []string{"flask", "requests"}},
			s:    snap("", 3000),
			want: 0,
		},
		{
			// Both manifests naming a client for the same database is one
			// idle port, not two findings.
			name: "node and python clients for one database",
			rep: project.Report{
				Package:            &project.PackageManifest{Dependencies: []string{"pg"}},
				PythonDependencies: []string{"psycopg2"},
			},
			s:    snap("", 3000),
			want: 1,
			txt:  "package.json",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := declaredDatabaseNotListening(tc.rep, tc.s)
			if len(got) != tc.want {
				t.Fatalf("got %d diagnostics, want %d: %+v", len(got), tc.want, got)
			}
			if tc.want == 0 {
				return
			}
			for _, d := range got {
				if d.ID != "DB-001" {
					t.Errorf("ID = %q, want DB-001", d.ID)
				}
				if d.Severity != SeverityInfo {
					t.Errorf("Severity = %v, want info", d.Severity)
				}
				if d.SuggestedFix != "" {
					t.Errorf("SuggestedFix = %q, want none", d.SuggestedFix)
				}
				if d.Explanation == "" {
					t.Error("DB-001 has no Explanation")
				}
			}
			if tc.txt != "" && !strings.Contains(got[0].Evidence, tc.txt) {
				t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, tc.txt)
			}
		})
	}
}

func TestRunCrossAppliesRulesInOrder(t *testing.T) {
	rules := []CrossRule{
		func(project.Report, process.Snapshot) []Diagnostic {
			return []Diagnostic{{ID: "X-001"}}
		},
		func(project.Report, process.Snapshot) []Diagnostic {
			return []Diagnostic{{ID: "Y-001"}}
		},
	}
	got := RunCross(project.Report{}, process.Snapshot{}, rules)
	if len(got) != 2 || got[0].ID != "X-001" || got[1].ID != "Y-001" {
		t.Errorf("RunCross order = %+v", got)
	}
}
