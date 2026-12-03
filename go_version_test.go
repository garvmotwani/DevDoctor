package main

import (
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/tools"
)

// TestInstalledGoVersion is the Go half of the tool-evidence boundary: a rule
// may only compare versions that were actually read.
func TestInstalledGoVersion(t *testing.T) {
	goTool := tools.Tool{Name: "Go", Command: "go"}
	nodeTool := tools.Tool{Name: "Node.js", Command: "node"}

	ready := tools.Result{Tool: goTool, Status: tools.StatusOK, Version: "1.27.0"}
	missing := tools.Result{Tool: goTool, Status: tools.StatusNotFound}
	unreadable := tools.Result{Tool: goTool, Status: tools.StatusError}
	node := tools.Result{Tool: nodeTool, Status: tools.StatusOK, Version: "24.20.0"}

	cases := []struct {
		name    string
		results []tools.Result
		want    string
	}{
		{"go found", []tools.Result{node, ready}, "1.27.0"},
		{"go absent", []tools.Result{node, missing}, ""},
		{"go version unreadable", []tools.Result{unreadable}, ""},
		{"no tools checked", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := installedGoVersion(tc.results); got != tc.want {
				t.Errorf("installedGoVersion() = %q, want %q", got, tc.want)
			}
			// The generic helper must not confuse one tool with another.
			if got := installedVersion(tc.results, "go"); got != tc.want {
				t.Errorf("installedVersion(go) = %q, want %q", got, tc.want)
			}
		})
	}
}
