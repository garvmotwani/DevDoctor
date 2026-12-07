package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/diagnostics"
	"github.com/garvmotwani/DevDoctor/internal/process"
	"github.com/garvmotwani/DevDoctor/internal/project"
	"github.com/garvmotwani/DevDoctor/internal/system"
	"github.com/garvmotwani/DevDoctor/internal/tools"
)

func sampleResult() result {
	return result{
		System: system.Info{OS: "windows", Architecture: "amd64"},
		Tools: []tools.Result{
			{
				Tool:    tools.Tool{Name: "Git", Command: "git"},
				Status:  tools.StatusOK,
				Version: "2.51.0",
				Path:    `C:\Users\secret-user\bin\git.exe`,
			},
			{
				Tool:   tools.Tool{Name: "Docker", Command: "docker"},
				Status: tools.StatusNotFound,
			},
			{
				Tool:   tools.Tool{Name: "Python", Command: "python"},
				Status: tools.StatusError,
				Path:   `C:\Users\secret-user\python.exe`,
				Err:    errors.New("boom: internal detail"),
			},
		},
		Report: project.Report{
			Root:  `C:\work\some-project`,
			Facts: []project.Fact{{Label: "Node.js project"}, {Label: "package manager", Detail: "npm"}},
		},
		Ports: process.Snapshot{Ports: []process.Listener{
			{Port: 8000, Protocol: "tcp", PID: 14232, Process: "vite"},
			{Port: 3000, Protocol: "tcp", PID: 4711}, // name not readable
		}},
		Diagnostics: []diagnostics.Diagnostic{
			{
				ID:          "PY-001",
				Severity:    diagnostics.SeverityInfo,
				Title:       "No Python environment detected",
				Description: "noted",
				Evidence:    "requirements.txt exists",
			},
			{
				ID:           "DEP-001",
				Severity:     diagnostics.SeverityWarning,
				Title:        "Node dependencies may not be installed",
				Description:  "node_modules is missing",
				Explanation:  "the rule compared two names",
				Evidence:     "package.json exists; node_modules does not exist.",
				SuggestedFix: "npm install",
			},
			{
				ID:          "GIT-001",
				Severity:    diagnostics.SeverityError,
				Title:       "Not a repository",
				Description: "no .git",
				Evidence:    ".git does not exist",
			},
		},
	}
}

func TestRenderJSONShape(t *testing.T) {
	var buf bytes.Buffer
	if err := renderJSON(&buf, sampleResult()); err != nil {
		t.Fatalf("renderJSON error: %v", err)
	}
	if !json.Valid(buf.Bytes()) {
		t.Fatalf("output is not valid JSON:\n%s", buf.String())
	}

	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	for _, key := range []string{"version", "schemaVersion", "root", "system", "tools", "ports", "facts", "diagnostics", "suppressed", "summary"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("JSON is missing top-level key %q", key)
		}
	}
	if got := doc["version"]; got != Version {
		t.Errorf("version = %v, want %v", got, Version)
	}
	if got := doc["schemaVersion"]; got != float64(jsonSchemaVersion) {
		t.Errorf("schemaVersion = %v, want %d", got, jsonSchemaVersion)
	}
	// The order of the top-level keys is part of the documented shape.
	v, sv, r := strings.Index(buf.String(), `"version"`), strings.Index(buf.String(), `"schemaVersion"`), strings.Index(buf.String(), `"root"`)
	if !(v >= 0 && v < sv && sv < r) {
		t.Errorf("top-level keys are not in the documented order: version=%d schemaVersion=%d root=%d", v, sv, r)
	}
	if got := doc["root"]; got != `C:\work\some-project` {
		t.Errorf("root = %v, want the scanned directory", got)
	}

	sys, ok := doc["system"].(map[string]any)
	if !ok || sys["os"] != "windows" || sys["architecture"] != "amd64" {
		t.Errorf("system = %v, want os/architecture", doc["system"])
	}

	toolList, ok := doc["tools"].([]any)
	if !ok || len(toolList) != 3 {
		t.Fatalf("tools = %v, want 3 entries", doc["tools"])
	}
	git := toolList[0].(map[string]any)
	if git["name"] != "Git" || git["status"] != "ok" || git["version"] != "2.51.0" {
		t.Errorf("git tool = %v, want name/status/version", git)
	}
	docker := toolList[1].(map[string]any)
	if docker["status"] != "not_found" {
		t.Errorf("docker status = %v, want not_found", docker["status"])
	}
	if _, ok := docker["version"]; ok {
		t.Errorf("docker should omit version when unknown, got %v", docker["version"])
	}
	python := toolList[2].(map[string]any)
	if python["status"] != "error" {
		t.Errorf("python status = %v, want error", python["status"])
	}

	facts, ok := doc["facts"].([]any)
	if !ok || len(facts) != 2 {
		t.Fatalf("facts = %v, want 2 entries", doc["facts"])
	}

	ports, ok := doc["ports"].([]any)
	if !ok || len(ports) != 2 {
		t.Fatalf("ports = %v, want 2 entries", doc["ports"])
	}
	first := ports[0].(map[string]any)
	if first["port"] != 8000.0 || first["protocol"] != "tcp" || first["process"] != "vite" || first["pid"] != 14232.0 {
		t.Errorf("ports[0] = %v, want port/protocol/process/pid", first)
	}
	second := ports[1].(map[string]any)
	if second["port"] != 3000.0 || second["pid"] != 4711.0 {
		t.Errorf("ports[1] = %v, want the port and the PID it does know", second)
	}
	if _, ok := second["process"]; ok {
		t.Errorf("an unreadable process name must be omitted, got %v", second["process"])
	}

	diags, ok := doc["diagnostics"].([]any)
	if !ok || len(diags) != 3 {
		t.Fatalf("diagnostics = %v, want 3 entries", doc["diagnostics"])
	}
	dep := diags[1].(map[string]any)
	for key, want := range map[string]string{
		"id":           "DEP-001",
		"severity":     "warning",
		"title":        "Node dependencies may not be installed",
		"description":  "node_modules is missing",
		"explanation":  "the rule compared two names",
		"evidence":     "package.json exists; node_modules does not exist.",
		"suggestedFix": "npm install",
	} {
		if dep[key] != want {
			t.Errorf("diagnostic %q = %v, want %q", key, dep[key], want)
		}
	}

	summary, ok := doc["summary"].(map[string]any)
	if !ok {
		t.Fatalf("summary = %v, want an object", doc["summary"])
	}
	if summary["info"] != 1.0 || summary["warnings"] != 1.0 || summary["errors"] != 1.0 {
		t.Errorf("summary = %v, want info 1, warnings 1, errors 1", summary)
	}
}

func TestRenderJSONOmitsToolPathsAndErrors(t *testing.T) {
	var buf bytes.Buffer
	if err := renderJSON(&buf, sampleResult()); err != nil {
		t.Fatalf("renderJSON error: %v", err)
	}
	out := buf.String()
	for _, forbidden := range []string{"secret-user", "git.exe", "python.exe", "boom", `"Path"`, `"Err"`} {
		if strings.Contains(out, forbidden) {
			t.Errorf("JSON must not contain %q:\n%s", forbidden, out)
		}
	}
}

func TestRenderJSONDeterministic(t *testing.T) {
	var first, second bytes.Buffer
	if err := renderJSON(&first, sampleResult()); err != nil {
		t.Fatalf("renderJSON error: %v", err)
	}
	if err := renderJSON(&second, sampleResult()); err != nil {
		t.Fatalf("renderJSON error: %v", err)
	}
	if first.String() != second.String() {
		t.Errorf("two renders differ:\n--- first ---\n%s\n--- second ---\n%s", first.String(), second.String())
	}
}

func TestRenderJSONEmptySlices(t *testing.T) {
	var buf bytes.Buffer
	if err := renderJSON(&buf, result{}); err != nil {
		t.Fatalf("renderJSON error: %v", err)
	}
	out := buf.String()
	for _, want := range []string{`"tools": []`, `"ports": []`, `"facts": []`, `"diagnostics": []`, `"suppressed": []`} {
		if !strings.Contains(out, want) {
			t.Errorf("empty result should encode %s, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "null") {
		t.Errorf("empty result must not contain null, got:\n%s", out)
	}
}

// TestRenderJSONNeverLeaksEnvValues is the machine-readable half of the
// secret-safety guarantee: .env values cannot appear because the parser
// never stores them, and this test proves the JSON document reflects
// that for a realistic file.
func TestRenderJSONNeverLeaksEnvValues(t *testing.T) {
	stubTools(t)
	stubPorts(t)
	const secret = "sk-live-DO-NOT-PRINT-12345"

	dir := writeFixture(t, map[string]string{
		".env":         "API_KEY=" + secret + "\nDATABASE_URL=\nnot a var line\n",
		".env.example": "API_KEY=\nDATABASE_URL=\nPORT=\n",
	})

	res, err := collect(dir)
	if err != nil {
		t.Fatalf("collect(%q) error: %v", dir, err)
	}

	var buf bytes.Buffer
	if err := renderJSON(&buf, res); err != nil {
		t.Fatalf("renderJSON error: %v", err)
	}
	if !json.Valid(buf.Bytes()) {
		t.Fatalf("output is not valid JSON:\n%s", buf.String())
	}

	out := buf.String()
	if strings.Contains(out, secret) {
		t.Fatalf("JSON leaked a .env value:\n%s", out)
	}
	// The names themselves are safe and useful, so they must survive.
	for _, want := range []string{"ENV-002", "ENV-003", "ENV-004", "PORT", "DATABASE_URL"} {
		if !strings.Contains(out, want) {
			t.Errorf("JSON should mention %q:\n%s", want, out)
		}
	}
}

// TestRenderHumanReportsBusyPorts checks the phase 7 output is visible
// in the default text report, with no fix command attached.
func TestRenderHumanReportsBusyPorts(t *testing.T) {
	res := result{Diagnostics: []diagnostics.Diagnostic{{
		ID:          "PORT-001",
		Severity:    diagnostics.SeverityInfo,
		Title:       "Port 8000 is in use",
		Description: "reported",
		Evidence:    "TCP listening socket on port 8000; process: vite; PID: 14232",
	}}}
	var buf bytes.Buffer
	renderHuman(&buf, res)
	out := buf.String()

	for _, want := range []string{"ℹ Port 8000 is in use", "PORT-001 (info)", "process: vite", "No problems found."} {
		if !strings.Contains(out, want) {
			t.Errorf("human output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(strings.ToLower(out), "kill") {
		t.Errorf("human output must not tell the user to kill anything:\n%s", out)
	}
}

func TestRenderHumanKeepsTextLayout(t *testing.T) {
	var buf bytes.Buffer
	renderHuman(&buf, sampleResult())
	out := buf.String()

	for _, want := range []string{
		"DevDoctor v" + Version,
		"SYSTEM",
		"OS: windows",
		"Architecture: amd64",
		"DEVELOPER TOOLS",
		"✓ Git      2.51.0",
		"✗ Docker   Not found",
		"✗ Python   Found but could not get version",
		"PROJECT",
		"Scanning: " + `C:\work\some-project`,
		"✓ package manager — npm",
		"DIAGNOSIS",
		"[1] ℹ No Python environment detected",
		"Evidence: package.json exists; node_modules does not exist.",
		"        npm install",
		"2 problems found.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("human output missing %q:\n%s", want, out)
		}
	}
	// Tool paths are machine detail and never appear in the text report.
	if strings.Contains(out, "secret-user") {
		t.Errorf("human output must not contain tool paths:\n%s", out)
	}
}

// TestRenderHumanExplainFlag checks the opt-in half of the CLI: the default
// report is unchanged, and --explain adds the rule's account of itself.
func TestRenderHumanExplainFlag(t *testing.T) {
	var plain bytes.Buffer
	renderHuman(&plain, sampleResult())
	if strings.Contains(plain.String(), "How this was decided:") {
		t.Errorf("default report should not explain:\n%s", plain.String())
	}

	var explained bytes.Buffer
	renderHumanWith(&explained, sampleResult(), true)
	out := explained.String()
	for _, want := range []string{"How this was decided:", "the rule compared two names"} {
		if !strings.Contains(out, want) {
			t.Errorf("explained report missing %q:\n%s", want, out)
		}
	}
	// Only the diagnostic that has an explanation gets the extra block.
	if got := strings.Count(out, "How this was decided:"); got != 1 {
		t.Errorf("explanation blocks = %d, want 1", got)
	}
}

func TestRenderHumanNamesSuppressedRules(t *testing.T) {
	res := result{
		Diagnostics: []diagnostics.Diagnostic{
			{ID: "PY-001", Severity: diagnostics.SeverityInfo, Title: "note"},
		},
		Suppressed: []string{"GIT-001"},
	}
	var buf bytes.Buffer
	renderHuman(&buf, res)
	out := buf.String()
	if want := "Suppressed by .devdoctorignore: GIT-001."; !strings.Contains(out, want) {
		t.Errorf("human output missing %q:\n%s", want, out)
	}
}

func TestRenderJSONListsSuppressedRules(t *testing.T) {
	res := sampleResult()
	res.Suppressed = []string{"GIT-001", "PORT-001"}

	var buf bytes.Buffer
	if err := renderJSON(&buf, res); err != nil {
		t.Fatalf("renderJSON error: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	list, ok := doc["suppressed"].([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("suppressed = %v, want two IDs", doc["suppressed"])
	}
	if list[0] != "GIT-001" || list[1] != "PORT-001" {
		t.Errorf("suppressed = %v, want the IDs in order", list)
	}
}

func TestRenderHumanNoProblems(t *testing.T) {
	res := result{Diagnostics: []diagnostics.Diagnostic{
		{ID: "PY-001", Severity: diagnostics.SeverityInfo, Title: "note"},
	}}
	var buf bytes.Buffer
	renderHuman(&buf, res)
	if !strings.Contains(buf.String(), "No problems found.") {
		t.Errorf("info-only run should say no problems:\n%s", buf.String())
	}
}

// TestRenderJSONKeepsFactOrder pins the order of new project facts (such as
// the script summary) in the machine-readable document, so --json output is
// byte-identical between runs.
func TestRenderJSONKeepsFactOrder(t *testing.T) {
	res := result{Report: project.Report{Facts: []project.Fact{
		{Label: "Node.js project"},
		{Label: "scripts", Detail: "build, dev, test"},
		{Label: "Node.js version", Detail: ">=20"},
	}}}

	var first, second bytes.Buffer
	if err := renderJSON(&first, res); err != nil {
		t.Fatalf("renderJSON error: %v", err)
	}
	if err := renderJSON(&second, res); err != nil {
		t.Fatalf("renderJSON error: %v", err)
	}
	if first.String() != second.String() {
		t.Fatalf("two renders differ:\n%s\n%s", first.String(), second.String())
	}

	out := first.String()
	scriptAt := strings.Index(out, `"scripts"`)
	versionAt := strings.Index(out, `"Node.js version"`)
	if scriptAt < 0 || versionAt < 0 || scriptAt > versionAt {
		t.Errorf("facts are out of order:\n%s", out)
	}
}

// TestRenderHumanShowsScriptFacts covers the terminal half of the same
// guarantee: new facts ride along with the existing fact list.
func TestRenderHumanShowsScriptFacts(t *testing.T) {
	res := result{Report: project.Report{Facts: []project.Fact{
		{Label: "scripts", Detail: "build, dev, test"},
	}}}
	var buf bytes.Buffer
	renderHuman(&buf, res)
	if want := "✓ scripts — build, dev, test"; !strings.Contains(buf.String(), want) {
		t.Errorf("human output missing %q:\n%s", want, buf.String())
	}
}
