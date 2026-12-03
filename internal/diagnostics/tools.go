package diagnostics

import (
	"fmt"

	"github.com/garvmotwani/DevDoctor/internal/tools"
)

// ToolRule is the toolchain counterpart of Rule: a pure function of the
// developer-tool checks one scan ran.
//
// The check list is selected from project evidence before it is executed, so a
// result can only appear here because something in the project calls for that
// tool. Keeping this a separate engine means project rules stay functions of a
// Report, exactly as port and cross rules stay functions of their own inputs.
type ToolRule func([]tools.Result) []Diagnostic

// ToolRules returns the toolchain rules in display order.
func ToolRules() []ToolRule {
	return []ToolRule{
		missingRequiredTool,
	}
}

// RunTools applies each tool rule in order and concatenates the results,
// mirroring Run, RunPorts and RunCross.
func RunTools(results []tools.Result, rules []ToolRule) []Diagnostic {
	var out []Diagnostic
	for _, rule := range rules {
		out = append(out, rule(results)...)
	}
	return out
}

// missingRequiredTool implements TOOL-001: the project requires a tool whose
// command is not on PATH.
//
// Warning, because the evidence is not a heuristic. The project's own marker
// files put the tool on the check list, and the lookup failed: nothing can be
// installed, built or run there until the tool is installed. Leaving this to
// the tools panel was the one case where the scan saw a blocking problem and
// still reported the project as healthy.
//
// A tool that is present but whose version could not be read is deliberately
// not reported: the executable exists, and how a tool prints its version is
// not a fault in the project.
func missingRequiredTool(results []tools.Result) []Diagnostic {
	var out []Diagnostic
	for _, r := range results {
		if r.Status != tools.StatusNotFound {
			continue
		}
		out = append(out, Diagnostic{
			ID:       "TOOL-001",
			Severity: SeverityWarning,
			Title:    fmt.Sprintf("%s is required but not installed", r.Tool.Name),
			Description: fmt.Sprintf("This project's files require %s, but the %q command is not on your PATH. "+
				"Installing, building or running the project will fail until %s is available. "+
				"DevDoctor only reports this; it never installs or changes a toolchain.",
				r.Tool.Name, r.Tool.Command, r.Tool.Name),
			Evidence: fmt.Sprintf("The project requires %s; the %q command was not found on PATH.", r.Tool.Name, r.Tool.Command),
			Explanation: "The check list is built from the project's own marker files (package.json, go.mod, a Dockerfile, a .git directory, …), " +
				"so a tool appears here only because something in the project needs it, and the check itself is a single lookup of that executable on PATH. " +
				"A tool that is found but whose version cannot be read is left out on purpose: the executable exists, which is a different situation.",
			// No SuggestedFix: installing a toolchain is environment-specific.
		})
	}
	return out
}
