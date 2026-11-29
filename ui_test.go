package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
		{"NODE-001", "node", "Node.js"},
		{"SCRIPT-002", "node", "Node.js"},
		{"PORT-001", "ports", "Ports"},
		{"PROC-001", "ports", "Ports"},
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
		"node":         "Node.js",
		"ports":        "Ports",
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

func TestDashboardHasRescanButton(t *testing.T) {
	html, err := renderDashboard(sampleResult())
	if err != nil {
		t.Fatalf("renderDashboard: %v", err)
	}
	for _, want := range []string{`id="rescan"`, ">Rescan</button>", "window.location.reload()"} {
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
