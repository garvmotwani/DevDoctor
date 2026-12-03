package main

import (
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/tools"
)

// TestInstalledNodeVersion covers the boundary between tool evidence and the
// report: rules must see a version only when Node was found and understood.
func TestInstalledNodeVersion(t *testing.T) {
	nodeTool := tools.Tool{Name: "Node.js", Command: "node"}
	gitTool := tools.Tool{Name: "Git", Command: "git"}

	ready := tools.Result{Tool: nodeTool, Status: tools.StatusOK, Version: "20.11.0"}
	missing := tools.Result{Tool: nodeTool, Status: tools.StatusNotFound}
	unreadable := tools.Result{Tool: nodeTool, Status: tools.StatusError}
	git := tools.Result{Tool: gitTool, Status: tools.StatusOK, Version: "2.51.0"}

	cases := []struct {
		name    string
		results []tools.Result
		want    string
	}{
		{"node found", []tools.Result{git, ready}, "20.11.0"},
		{"node absent", []tools.Result{git, missing}, ""},
		{"node version unreadable", []tools.Result{unreadable}, ""},
		{"no tools checked", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := installedNodeVersion(tc.results); got != tc.want {
				t.Errorf("installedNodeVersion() = %q, want %q", got, tc.want)
			}
		})
	}
}
