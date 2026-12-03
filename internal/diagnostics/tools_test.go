package diagnostics

import (
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/tools"
)

// toolResult is one check outcome, shaped the way the tool checker reports it.
func toolResult(name, command string, status tools.Status) tools.Result {
	return tools.Result{Tool: tools.Tool{Name: name, Command: command}, Status: status}
}

func TestMissingRequiredTool(t *testing.T) {
	results := []tools.Result{
		toolResult("Git", "git", tools.StatusOK),
		toolResult("Node.js", "node", tools.StatusNotFound),
		toolResult("npm", "npm", tools.StatusNotFound),
		toolResult("Docker", "docker", tools.StatusError),
	}

	got := RunTools(results, ToolRules())

	if len(got) != 2 {
		t.Fatalf("got %d diagnostics, want one per missing tool: %+v", len(got), got)
	}
	for _, d := range got {
		if d.ID != "TOOL-001" {
			t.Errorf("ID = %q, want TOOL-001", d.ID)
		}
		if d.Severity != SeverityWarning {
			t.Errorf("%s severity = %v, want a warning", d.ID, d.Severity)
		}
		if d.SuggestedFix != "" {
			t.Errorf("%s should not suggest a command, got %q", d.ID, d.SuggestedFix)
		}
		if d.Explanation == "" {
			t.Errorf("%s has no Explanation", d.ID)
		}
	}
	if !strings.Contains(got[0].Title, "Node.js") || !strings.Contains(got[1].Title, "npm") {
		t.Errorf("titles = %q, %q; want one per missing tool in check order", got[0].Title, got[1].Title)
	}
	if !strings.Contains(got[0].Evidence, "node") {
		t.Errorf("Evidence = %q, want the command that was missing", got[0].Evidence)
	}
}

func TestMissingRequiredToolStaysQuiet(t *testing.T) {
	cases := []struct {
		name    string
		results []tools.Result
	}{
		{"no checks required", nil},
		{"every tool found", []tools.Result{
			toolResult("Go", "go", tools.StatusOK),
			toolResult("Git", "git", tools.StatusOK),
		}},
		// A tool that exists but whose version could not be read is not the
		// same finding as a tool that is absent.
		{"unreadable version", []tools.Result{
			toolResult("Python", "python", tools.StatusError),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNone(t, RunTools(tc.results, ToolRules()))
		})
	}
}

func TestToolRulesAreDeterministic(t *testing.T) {
	results := []tools.Result{
		toolResult("Go", "go", tools.StatusNotFound),
		toolResult("pip", "pip", tools.StatusNotFound),
	}
	first := RunTools(results, ToolRules())
	second := RunTools(results, ToolRules())
	if len(first) != len(second) || len(first) != 2 {
		t.Fatalf("two runs disagree: %d and %d diagnostics", len(first), len(second))
	}
	for i := range first {
		if first[i].Title != second[i].Title || first[i].Evidence != second[i].Evidence {
			t.Errorf("run %d differs between calls: %+v vs %+v", i, first[i], second[i])
		}
	}
}
