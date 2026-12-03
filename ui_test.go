package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/tools"
)

func TestDashboardListenerUsesLoopback(t *testing.T) {
	listener, err := dashboardListener()
	if err != nil {
		t.Fatalf("dashboardListener: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() || addr.Port < 8080 || addr.Port > 8089 {
		t.Errorf("listener address = %v, want loopback port 8080–8089", listener.Addr())
	}
}

func TestDashboardRendersAndEscapesProjectText(t *testing.T) {
	res := sampleResult()
	res.Report.Facts[0].Label = `<script>alert("xss")</script>`
	html, err := renderDashboard(res)
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	if strings.Contains(html, `<script>alert`) {
		t.Fatalf("dashboard did not escape project text: %s", html)
	}
	for _, want := range []string{"DevDoctor", "Developer tools", "Diagnosis", "&lt;script&gt;"} {
		if !strings.Contains(html, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}
}

func TestHealthSummaryWording(t *testing.T) {
	tests := []struct {
		name string
		s    jsonSummary
		want string
	}{
		{"clean", jsonSummary{}, "Project looks healthy"},
		{"info only", jsonSummary{Info: 3}, "Project looks healthy"},
		{"one warning", jsonSummary{Warnings: 1}, "1 warning needs attention"},
		{"two warnings", jsonSummary{Warnings: 2}, "2 warnings need attention"},
		{"one error", jsonSummary{Errors: 1}, "1 error needs attention"},
		{"two errors", jsonSummary{Errors: 2}, "2 errors need attention"},
		{"mixed", jsonSummary{Warnings: 2, Errors: 1, Info: 4}, "2 warnings and 1 error need attention"},
		{"mixed single", jsonSummary{Warnings: 1, Errors: 1}, "1 warning and 1 error need attention"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := healthSummary(tc.s); got != tc.want {
				t.Errorf("healthSummary(%+v) = %q, want %q", tc.s, got, tc.want)
			}
		})
	}
}

func TestDiagnosticCategoryMapping(t *testing.T) {
	tests := []struct {
		id        string
		wantKey   string
		wantLabel string
	}{
		{"DEP-001", "dependencies", "Dependencies"},
		{"DEP-002", "dependencies", "Dependencies"},
		{"ENV-004", "environment", "Environment"},
		{"SEC-001", "security", "Security"},
		{"SEC-004", "security", "Security"},
		{"NODE-001", "node", "Node.js"},
		{"SCRIPT-002", "node", "Node.js"},
		{"PORT-001", "ports", "Ports"},
		{"PROC-001", "ports", "Ports"},
		{"TOOL-001", "tools", "Developer tools"},
		{"GIT-001", "git", "Git"},
		{"PY-001", "python", "Python"},
		{"PKG-001", "project", "Project configuration"},
		{"FUTURE-001", "other", "Other"},
		{"", "other", "Other"},
	}
	for _, tc := range tests {
		got := categoryForID(tc.id)
		if got.Key != tc.wantKey || got.Label != tc.wantLabel {
			t.Errorf("categoryForID(%q) = %+v, want key %q label %q", tc.id, got, tc.wantKey, tc.wantLabel)
		}
	}
}

func TestDashboardHasFilterControls(t *testing.T) {
	html, err := renderDashboard(sampleResult())
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	for key, label := range map[string]string{
		"all":          "All",
		"warnings":     "Warnings",
		"information":  "Information",
		"dependencies": "Dependencies",
		"environment":  "Environment",
		"security":     "Security",
		"node":         "Node.js",
		"ports":        "Ports",
		"tools":        "Developer tools",
		"git":          "Git",
	} {
		if !strings.Contains(html, `data-filter="`+key+`"`) {
			t.Errorf("dashboard missing filter key %q", key)
		}
		if !strings.Contains(html, ">"+label+"</button>") {
			t.Errorf("dashboard missing filter label %q", label)
		}
	}
	if !strings.Contains(html, `aria-pressed="false"`) {
		t.Error("filter buttons should start unpressed")
	}
	if !strings.Contains(html, `data-category="dependencies"`) || !strings.Contains(html, `data-severity="warning"`) {
		t.Error("diagnostics should carry category and severity attributes")
	}
}

// TestDashboardPutsDiagnosisBeforeReferencePanels guards the page order: the
// part that says what is wrong comes before the panels that only describe the
// machine and the project.
func TestDashboardPutsDiagnosisBeforeReferencePanels(t *testing.T) {
	html, err := renderDashboard(sampleResult())
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	diagnosis := strings.Index(html, "<h2>Diagnosis</h2>")
	tools := strings.Index(html, "<h2>Developer tools</h2>")
	facts := strings.Index(html, "<h2>Project facts</h2>")
	if diagnosis < 0 || tools < 0 || facts < 0 {
		t.Fatalf("missing section headings: diagnosis=%d tools=%d facts=%d", diagnosis, tools, facts)
	}
	if diagnosis > tools || diagnosis > facts {
		t.Errorf("Diagnosis should come first; offsets: diagnosis=%d tools=%d facts=%d", diagnosis, tools, facts)
	}
}

// TestDashboardFoldsSystemIntoHeader keeps the OS and architecture in the hero
// line instead of spending a whole panel on two words.
func TestDashboardFoldsSystemIntoHeader(t *testing.T) {
	html, err := renderDashboard(sampleResult())
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	if strings.Contains(html, "<h2>System</h2>") {
		t.Error("System should not be its own panel")
	}
	hero := strings.Index(html, `class="hero"`)
	system := strings.Index(html, "windows · amd64")
	if hero < 0 || system < 0 {
		t.Fatalf("expected the hero to carry the system line: hero=%d system=%d", hero, system)
	}
	if strings.Count(html, "windows · amd64") != 1 {
		t.Error("system line should appear exactly once")
	}
}

func TestDashboardFiltersExistWithoutDiagnostics(t *testing.T) {
	res := sampleResult()
	res.Diagnostics = nil
	html, err := renderDashboard(res)
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	for _, want := range []string{`data-filter="all"`, "No diagnostics. Your project looks healthy.", "Project looks healthy"} {
		if !strings.Contains(html, want) {
			t.Errorf("dashboard missing %q with zero diagnostics", want)
		}
	}
}

func TestDashboardCopyButtonsOnlyForSuggestedFixes(t *testing.T) {
	html, err := renderDashboard(sampleResult())
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	// sampleResult has exactly one diagnostic with a suggested fix (DEP-001).
	if got := strings.Count(html, "class=\"copy\""); got != 1 {
		t.Fatalf("copy buttons = %d, want 1", got)
	}
	if !strings.Contains(html, `data-copy="npm install"`) {
		t.Error("copy button should carry the rule's suggested fix verbatim")
	}
	if !strings.Contains(html, "Copy fix") {
		t.Error("copy button label missing")
	}
}

// TestDashboardExplainsEachRule keeps the reasoning one click away, in the
// page itself: a themed disclosure rather than a tooltip or a second page.
func TestDashboardExplainsEachRule(t *testing.T) {
	html, err := renderDashboard(sampleResult())
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	for _, want := range []string{
		"<details><summary>How this was decided</summary>",
		"the rule compared two names",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}
	// The page has a second disclosure for its text report; only the
	// diagnostics should carry this one.
	if got := strings.Count(html, "<details><summary>How this was decided</summary>"); got != 1 {
		t.Errorf("explanation blocks = %d, want 1 (only diagnostics that carry one)", got)
	}
}

// TestDashboardOffersReportCopy keeps the shareable half of the page: the same
// text the CLI prints, rendered server-side by the same function, behind a
// disclosure and a copy button.
func TestDashboardOffersReportCopy(t *testing.T) {
	html, err := renderDashboard(sampleResult())
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	for _, want := range []string{
		`id="copy-report"`,
		">Copy report</button>",
		`id="report-text"`,
		`class="report-text"`,
		"<h2>Text report</h2>",
		"DIAGNOSIS",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}
	// The copied text is the CLI report, so it carries the reasoning too.
	if !strings.Contains(html, "How this was decided:") {
		t.Error("the text report should include each rule's reasoning")
	}
}

func TestDashboardNamesSuppressedRules(t *testing.T) {
	res := sampleResult()
	res.Suppressed = []string{"GIT-001", "PORT-001"}

	html, err := renderDashboard(res)
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	if got := "Suppressed by .devdoctorignore: GIT-001, PORT-001"; !strings.Contains(html, got) {
		t.Errorf("dashboard missing %q", got)
	}

	plain, err := renderDashboard(sampleResult())
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	if strings.Contains(plain, "Suppressed by .devdoctorignore") {
		t.Error("a run with nothing suppressed should not mention suppressions")
	}
}

func TestDashboardHasRescanButton(t *testing.T) {
	html, err := renderDashboard(sampleResult())
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	for _, want := range []string{`id="rescan"`, ">Rescan</button>", "rescan.addEventListener('click', refresh)"} {
		if !strings.Contains(html, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}
}

func TestDashboardEscapesDiagnosticTextAndFix(t *testing.T) {
	res := sampleResult()
	res.Diagnostics[1].Title = `<script>alert("xss")</script>`
	res.Diagnostics[1].SuggestedFix = `"><img src=x onerror=alert(1)>`
	html, err := renderDashboard(res)
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	for _, raw := range []string{"<script>alert", "<img src=x", `onerror=alert(1)>`} {
		if strings.Contains(html, raw) {
			t.Errorf("dashboard did not escape %q", raw)
		}
	}
	if !strings.Contains(html, "&lt;img src=x") {
		t.Error("escaped suggested fix text missing from dashboard")
	}
}

// TestDashboardShellIsServedBeforeScanning checks the first response needs no
// scan: the page arrives with a scanning state, and the results follow from
// /report. This is what stops a reload from sitting on a blank tab.
func TestDashboardShellIsServedBeforeScanning(t *testing.T) {
	stubPorts(t)
	scanned := false
	original := checkTools
	checkTools = func([]tools.Tool) []tools.Result { scanned = true; return nil }
	t.Cleanup(func() { checkTools = original })

	dir := writeFixture(t, map[string]string{"package.json": "{}"})
	rr := httptest.NewRecorder()
	dashboardHandler(dir).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if scanned {
		t.Error("serving the page should not run the tool checks")
	}
	body := rr.Body.String()
	for _, want := range []string{`data-scanning="true"`, `id="scanning-state"`, "Scanning…", `id="rescan"`} {
		if !strings.Contains(body, want) {
			t.Errorf("scanning page missing %q", want)
		}
	}
	if strings.Contains(body, "<h2>Diagnosis</h2>") {
		t.Error("the first response should not carry results")
	}
	if got := rr.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

func TestDashboardReportFragment(t *testing.T) {
	stubTools(t)
	stubPorts(t)
	dir := writeFixture(t, map[string]string{"package.json": "{}"})
	h := dashboardHandler(dir)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/report", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/html") {
		t.Errorf("content type = %q", rr.Header().Get("Content-Type"))
	}
	body := rr.Body.String()
	if !strings.Contains(body, "<h2>Diagnosis</h2>") {
		t.Error("fragment should contain the diagnosis")
	}
	if strings.Contains(body, "<!doctype html>") {
		t.Error("fragment should not be a whole page")
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/report", nil))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusMethodNotAllowed)
	}
}

// TestDashboardFullReportFallback covers the no-JavaScript path.
func TestDashboardFullReportFallback(t *testing.T) {
	stubTools(t)
	stubPorts(t)
	dir := writeFixture(t, map[string]string{"package.json": "{}"})
	rr := httptest.NewRecorder()
	dashboardHandler(dir).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/?scan=1", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{"<h2>Diagnosis</h2>", "<h2>Project facts</h2>"} {
		if !strings.Contains(body, want) {
			t.Errorf("finished page missing %q", want)
		}
	}
	if strings.Contains(body, `data-scanning="true"`) {
		t.Error("a finished page should not be in the scanning state")
	}
}

func TestDashboardAPI(t *testing.T) {
	stubTools(t)
	dir := writeFixture(t, map[string]string{"package.json": "{}"})
	h := dashboardHandler(dir)

	t.Run("json report", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/report", nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
		}
		if !strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json") {
			t.Errorf("content type = %q", rr.Header().Get("Content-Type"))
		}
		if !strings.Contains(rr.Body.String(), `"diagnostics"`) {
			t.Errorf("API response did not contain a report: %s", rr.Body.String())
		}
	})

	t.Run("reject non get", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/report", nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusMethodNotAllowed {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusMethodNotAllowed)
		}
	})
}
