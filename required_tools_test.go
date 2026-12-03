package main

import (
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/project"
)

// toolNames flattens requiredTools to the names the report will show, which is
// also their display order.
func toolNames(rep project.Report) string {
	var names []string
	for _, tool := range requiredTools(rep) {
		names = append(names, tool.Name)
	}
	return strings.Join(names, ", ")
}

func TestRequiredToolsFollowProjectEvidence(t *testing.T) {
	present := func(paths ...string) map[string]bool {
		m := make(map[string]bool, len(paths))
		for _, p := range paths {
			m[p] = true
		}
		return m
	}

	tests := []struct {
		name string
		rep  project.Report
		want string
	}{
		{
			name: "plain directory requires nothing",
			rep:  project.Report{Present: map[string]bool{}},
			want: "",
		},
		{
			name: "git repository requires Git",
			rep:  project.Report{Present: present(".git")},
			want: "Git",
		},
		{
			name: "npm project requires Node.js and npm",
			rep:  project.Report{Present: present("package.json", "package-lock.json")},
			want: "Node.js, npm",
		},
		{
			// No lockfile is the ordinary npm case: nothing has replaced it.
			name: "Node project without a lockfile keeps npm",
			rep:  project.Report{Present: present("package.json")},
			want: "Node.js, npm",
		},
		{
			name: "pnpm project does not require npm",
			rep:  project.Report{Present: present("package.json", "pnpm-lock.yaml")},
			want: "Node.js",
		},
		{
			name: "conflicting lockfiles still include npm",
			rep:  project.Report{Present: present("package.json", "package-lock.json", "yarn.lock")},
			want: "Node.js, npm",
		},
		{
			name: "Go module requires Go",
			rep:  project.Report{Present: present("go.mod")},
			want: "Go",
		},
		{
			name: "loose Go files require Go",
			rep:  project.Report{GoFiles: 2},
			want: "Go",
		},
		{
			name: "requirements.txt requires Python and pip",
			rep:  project.Report{Present: present("requirements.txt")},
			want: "Python, pip",
		},
		{
			name: "poetry project requires Python only",
			rep:  project.Report{Present: present("pyproject.toml", "poetry.lock")},
			want: "Python",
		},
		{
			name: "Dockerfile requires Docker",
			rep:  project.Report{Present: present("Dockerfile")},
			want: "Docker",
		},
		{
			name: "Compose file alone requires Docker",
			rep:  project.Report{Present: present("compose.yaml")},
			want: "Docker",
		},
		{
			name: "full stack keeps the catalogue order",
			rep: project.Report{
				Present: present(".git", "package.json", "package-lock.json", "requirements.txt",
					"go.mod", "Dockerfile"),
			},
			want: "Git, Node.js, npm, Python, Go, pip, Docker",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := toolNames(tc.rep); got != tc.want {
				t.Errorf("requiredTools() = %q, want %q", got, tc.want)
			}
		})
	}
}
