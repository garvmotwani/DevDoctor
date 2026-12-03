package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/diagnostics"
)

func TestRenderGitHubWritesAnnotations(t *testing.T) {
	var buf bytes.Buffer
	renderGitHub(&buf, sampleResult())
	out := buf.String()

	for _, want := range []string{
		"::warning title=DEP-001: Node dependencies may not be installed::",
		"::error title=GIT-001: Not a repository::",
		"::notice title=PY-001: No Python environment detected::",
		"::notice title=DevDoctor::",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("github output missing %q:\n%s", want, out)
		}
	}
	// An annotation carries text only: no fix command is ever run, and the
	// checks view does not need one repeated.
	if strings.Contains(out, "npm install") {
		t.Errorf("github output should not carry a fix command:\n%s", out)
	}
}

func TestRenderGitHubEscapesProjectText(t *testing.T) {
	res := result{Diagnostics: []diagnostics.Diagnostic{{
		ID:          "DEP-001",
		Severity:    diagnostics.SeverityWarning,
		Title:       "Title: with a colon",
		Description: "first line\r\nsecond line 100%",
		Evidence:    "package.json exists",
	}}}
	var buf bytes.Buffer
	renderGitHub(&buf, res)
	out := buf.String()

	// Two commands, two lines: a newline inside project text must not start
	// a workflow command of its own.
	if got := strings.Count(out, "\n"); got != 2 {
		t.Errorf("github output has %d lines, want 2:\n%s", got, out)
	}
	for _, want := range []string{"%0D", "%0A", "100%25"} {
		if !strings.Contains(out, want) {
			t.Errorf("github output missing escape %q:\n%s", want, out)
		}
	}
}

func TestExitCodeForFailOn(t *testing.T) {
	// sampleResult has one information note, one warning and one error.
	res := sampleResult()
	cases := []struct {
		failOn string
		want   int
	}{
		{"", exitProblems}, // the default level is warning
		{failOnWarning, exitProblems},
		{failOnError, exitProblems},
		{failOnInfo, exitProblems},
		{failOnNone, exitOK},
	}
	for _, tc := range cases {
		if got := exitCodeFor(res.Diagnostics, tc.failOn); got != tc.want {
			t.Errorf("exitCodeFor(..., %q) = %d, want %d", tc.failOn, got, tc.want)
		}
	}

	notes := []diagnostics.Diagnostic{{ID: "PY-001", Severity: diagnostics.SeverityInfo}}
	if got := exitCodeFor(notes, ""); got != exitOK {
		t.Errorf("an information note alone should exit %d, got %d", exitOK, got)
	}
	if got := exitCodeFor(notes, failOnInfo); got != exitProblems {
		t.Errorf("--fail-on info should make a note exit %d, got %d", exitProblems, got)
	}
	if got := exitCodeFor(nil, failOnError); got != exitOK {
		t.Errorf("a clean scan should exit %d, got %d", exitOK, got)
	}
}
