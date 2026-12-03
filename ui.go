package main

import (
	"bytes"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/garvmotwani/DevDoctor/internal/diagnostics"
	"github.com/garvmotwani/DevDoctor/internal/system"
)

// serveDashboard hosts the DevDoctor dashboard on the first available
// loopback port between 8080 and 8089. Binding explicitly to 127.0.0.1 means
// project metadata never leaves the machine, even on an untrusted network.
// The callback runs only after the listener is ready, so the printed URL is
// always the address that DevDoctor actually owns.
func serveDashboard(root string, ready func(addr string)) error {
	listener, err := dashboardListener()
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           dashboardHandler(root),
		ReadHeaderTimeout: 5 * time.Second,
	}
	ready(listener.Addr().String())
	return server.Serve(listener)
}

// dashboardListener claims a local dashboard port. A fixed port is convenient
// until it conflicts with the very development server DevDoctor is meant to
// diagnose, so try a small predictable range instead of failing unnecessarily.
func dashboardListener() (net.Listener, error) {
	var lastErr error
	for port := 8080; port <= 8089; port++ {
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			return listener, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("could not find a free local dashboard port (tried 8080–8089): %w", lastErr)
}

// dashboardHandler is separate from the server so it can be exercised without
// opening a port.
//
// A page load deliberately does not scan. A scan waits on several child
// processes, so holding the HTML back for it left the browser on a blank tab
// for about two seconds. The page is served immediately with a scanning state
// and fetches /report for the results.
func dashboardHandler(root string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		// Without JavaScript the page would sit on its scanning state forever,
		// so ?scan=1 renders the finished report in this response instead.
		if r.URL.Query().Get("scan") == "1" {
			res, err := collect(root)
			if err != nil {
				http.Error(w, "Could not scan project: "+err.Error(), http.StatusInternalServerError)
				return
			}
			if err := dashboardTemplate.ExecuteTemplate(w, "page", newDashboardView(res)); err != nil {
				return
			}
			return
		}
		if err := dashboardTemplate.ExecuteTemplate(w, "page", scanningView(root)); err != nil {
			return
		}
	})
	// /report is the fragment holding the scan results. It comes from the same
	// template as a full page, so project text is escaped once on the server and
	// the browser only ever inserts DevDoctor's own markup.
	mux.HandleFunc("/report", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		res, err := collect(root)
		if err != nil {
			http.Error(w, "Could not scan project: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if err := dashboardTemplate.ExecuteTemplate(w, "report", newDashboardView(res)); err != nil {
			return
		}
	})
	mux.HandleFunc("/api/report", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		res, err := collect(root)
		if err != nil {
			http.Error(w, "Could not scan project: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := renderJSON(w, res); err != nil {
			return
		}
	})
	return mux
}

// dashboardView is everything the template needs. Building it in one place
// keeps the served page and the test rendering identical, and keeps the
// template free of logic beyond ranging over prepared slices.
type dashboardView struct {
	Root        string // absolute project path, shown in the header
	Scanning    bool   // true on the immediately-served page, before results exist
	Result      result
	Summary     jsonSummary
	Health      string // plain-language headline derived from the summary
	InfoNote    string // informational count, deliberately worded as not a problem
	Diagnostics []diagnosticView
	Filters     []filterView

	// Suppressed is the comma-joined list of rule IDs .devdoctorignore
	// removed, so the page can say the list is shorter than the evidence.
	Suppressed string

	// ReportText is the same text the command line prints, rendered by the
	// same function. The page offers it for copying rather than rebuilding
	// the format in JavaScript, so the two can never drift apart.
	ReportText string
}

// diagnosticView is a diagnostic plus the category the dashboard filters on.
// The diagnostic itself is embedded so the template keeps reading .ID, .Title
// and the rest exactly as before.
type diagnosticView struct {
	diagnostics.Diagnostic
	Category    string // human-readable, e.g. "Node.js"
	CategoryKey string // stable filter value, e.g. "node"
}

// filterView is one filter control. Key matches a severity name
// ("warning", "info") or a category key, and "all" restores everything.
type filterView struct {
	Key   string
	Label string
}

// diagnosticCategory is a stable grouping derived from a diagnostic ID.
type diagnosticCategory struct {
	Key   string
	Label string
}

var (
	categoryDependencies = diagnosticCategory{Key: "dependencies", Label: "Dependencies"}
	categoryEnvironment  = diagnosticCategory{Key: "environment", Label: "Environment"}
	categorySecurity     = diagnosticCategory{Key: "security", Label: "Security"}
	categoryNode         = diagnosticCategory{Key: "node", Label: "Node.js"}
	categoryPorts        = diagnosticCategory{Key: "ports", Label: "Ports"}
	categoryTools        = diagnosticCategory{Key: "tools", Label: "Developer tools"}
	categoryGit          = diagnosticCategory{Key: "git", Label: "Git"}
	categoryPython       = diagnosticCategory{Key: "python", Label: "Python"}
	categoryGo           = diagnosticCategory{Key: "go", Label: "Go"}
	categoryProject      = diagnosticCategory{Key: "project", Label: "Project configuration"}
	categoryOther        = diagnosticCategory{Key: "other", Label: "Other"}
)

// categoryForID maps an ID prefix to its category. Rules never label
// themselves, so this mapping is the single place that decides where a
// diagnostic appears; an unknown prefix falls back to "Other" instead of
// being hidden or guessed at.
func categoryForID(id string) diagnosticCategory {
	prefix := id
	if i := strings.IndexByte(prefix, '-'); i >= 0 {
		prefix = prefix[:i]
	}
	switch prefix {
	case "DEP", "DB":
		return categoryDependencies
	case "ENV":
		return categoryEnvironment
	case "SEC":
		return categorySecurity
	case "NODE", "SCRIPT":
		return categoryNode
	case "PORT", "PROC":
		return categoryPorts
	case "TOOL":
		return categoryTools
	case "GIT":
		return categoryGit
	case "PY":
		return categoryPython
	case "GO":
		return categoryGo
	case "PKG":
		return categoryProject
	default:
		return categoryOther
	}
}

// dashboardFilters lists the filter controls in display order. Severity
// filters come first because "is anything wrong?" is the usual question;
// categories follow in the order they were introduced.
func dashboardFilters() []filterView {
	return []filterView{
		{Key: "all", Label: "All"},
		{Key: "warnings", Label: "Warnings"},
		{Key: "information", Label: "Information"},
		{Key: "dependencies", Label: "Dependencies"},
		{Key: "environment", Label: "Environment"},
		{Key: "security", Label: "Security"},
		{Key: "node", Label: "Node.js"},
		{Key: "ports", Label: "Ports"},
		{Key: "tools", Label: "Developer tools"},
		{Key: "git", Label: "Git"},
		{Key: "python", Label: "Python"},
		{Key: "go", Label: "Go"},
		{Key: "project", Label: "Project configuration"},
	}
}

// healthSummary turns the existing severity counts into one sentence. It uses
// only the counts derived from rule severities, so the wording can never
// disagree with the exit code or the JSON summary.
func healthSummary(s jsonSummary) string {
	problems := s.Warnings + s.Errors
	if problems == 0 {
		return "Project looks healthy"
	}
	var parts []string
	if s.Warnings > 0 {
		parts = append(parts, countNoun(s.Warnings, "warning"))
	}
	if s.Errors > 0 {
		parts = append(parts, countNoun(s.Errors, "error"))
	}
	verb := "need"
	if problems == 1 {
		verb = "needs"
	}
	return strings.Join(parts, " and ") + " " + verb + " attention"
}

// countNoun renders "1 warning" or "2 warnings".
func countNoun(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// infoNote keeps informational results visible while saying plainly that they
// are not problems.
func infoNote(n int) string {
	switch n {
	case 0:
		return "No informational notes"
	case 1:
		return "1 informational note, not treated as a problem"
	default:
		return fmt.Sprintf("%d informational notes, not treated as problems", n)
	}
}

// newDashboardView prepares the template data from one scan result.
func newDashboardView(res result) dashboardView {
	summary := summarize(res.Diagnostics)
	diags := make([]diagnosticView, 0, len(res.Diagnostics))
	for _, d := range res.Diagnostics {
		c := categoryForID(d.ID)
		diags = append(diags, diagnosticView{
			Diagnostic:  d,
			Category:    c.Label,
			CategoryKey: c.Key,
		})
	}
	var report bytes.Buffer
	renderHumanWith(&report, res, true)

	return dashboardView{
		Root:        res.Report.Root,
		Result:      res,
		Summary:     summary,
		Health:      healthSummary(summary),
		InfoNote:    infoNote(summary.Info),
		Diagnostics: diags,
		Filters:     dashboardFilters(),
		Suppressed:  strings.Join(res.Suppressed, ", "),
		ReportText:  report.String(),
	}
}

// scanningView is everything the page needs before a scan has run. The header
// can be drawn from facts the process already has, so the first response needs
// no disk or process work at all.
func scanningView(root string) dashboardView {
	return dashboardView{
		Root:     root,
		Scanning: true,
		Result:   result{System: system.GetInfo()},
	}
}

// dashboardTemplate is self-contained on purpose: inline CSS, inline
// JavaScript and no external assets, so the dashboard works offline and
// nothing from a project can be loaded as code.
//
// Safety rules the template and its script follow:
//   - project-derived text only ever appears through html/template actions,
//     which escape it for text and attribute contexts;
//   - the script reads text from data attributes and writes with textContent,
//     never innerHTML;
//   - the only command DevDoctor displays is the SuggestedFix string a rule
//     already produced, and the dashboard can copy it but never run it.
//
// dashboardPageHTML is the whole page, including the two named parts it uses:
// "scanning" for the state before a scan, and "report" for the results, which
// /report serves on its own.
var dashboardPageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>DevDoctor</title><style>
:root{color-scheme:light;font-family:system-ui,-apple-system,"Segoe UI",Helvetica,Arial,sans-serif;background:#f7f7f4;color:#0a0a0a}
body{max-width:1100px;margin:0 auto;padding:24px 20px 40px;line-height:1.45}
.hero{display:flex;justify-content:space-between;gap:24px;align-items:center;border:2px solid #0a0a0a;padding:10px 14px}
h1{margin:0;font-size:.8rem;font-weight:700;letter-spacing:.2em;text-transform:uppercase}
h1 .meta{letter-spacing:.12em;font-weight:600}
h2{margin:0 0 12px;font-size:.68rem;font-weight:700;letter-spacing:.16em;text-transform:uppercase;color:#55554f}
.sub{color:#55554f;margin:4px 0 0;font-size:.8rem}
.actions{display:flex;gap:10px;align-items:center;flex-wrap:wrap}
.actions a{color:#0a0a0a;text-decoration:underline;font-size:.72rem;font-weight:700;letter-spacing:.12em;text-transform:uppercase}
.grid{display:grid;grid-template-columns:repeat(3,1fr);gap:12px;margin:14px 0}
.card{border:2px solid #0a0a0a;background:#fff;padding:14px 16px}
.card:first-child{background:#d8ff3e}
.panel{border:2px solid #0a0a0a;background:transparent;padding:16px 18px;margin:14px 0}
.number{font-size:2.75rem;font-weight:800;line-height:1;letter-spacing:-.02em}
.card .meta{display:block;margin-top:6px;text-transform:uppercase;letter-spacing:.14em;font-size:.68rem;font-weight:700}
.warn{color:#c8341c}.error{color:#a30f0f}.info{color:#0a0a0a}
.healthline{margin:0;font-size:2.875rem;line-height:1.03;font-weight:800;letter-spacing:-.025em}
.healthline.meta{font-size:1.5rem;letter-spacing:0;font-weight:700}
button:disabled{cursor:progress;background:#f7f7f4;color:#55554f}
ul{padding-left:20px;margin:0}li{margin:6px 0}
.diag{border:2px solid #0a0a0a;border-left-width:6px;border-left-color:#55554f;padding:12px 14px;margin:10px 0;background:#fff}
.diag strong{font-size:1.02rem}
.diag.warning{border-left-color:#c8341c}.diag.error{border-left-color:#a30f0f}
.diag p{margin:6px 0}
.meta{color:#55554f;font-size:.85rem}
.fixrow{display:flex;gap:10px;align-items:center;flex-wrap:wrap;margin-top:4px}
.fix{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;background:#f7f7f4;border:2px solid #0a0a0a;padding:6px 9px;display:inline-block;word-break:break-word}
.diag details{margin-top:8px}.diag summary{cursor:pointer;font-size:.72rem;font-weight:700;letter-spacing:.12em;text-transform:uppercase}
.diag details p{margin:6px 0 0;font-size:.85rem;color:#55554f}
.report-text{margin:10px 0 0;padding:10px 12px;background:#f7f7f4;border:2px solid #0a0a0a;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:.78rem;line-height:1.5;white-space:pre-wrap;overflow:auto;max-height:420px}
.filters{display:flex;flex-wrap:wrap;gap:8px;margin-bottom:12px}
button{font:inherit;font-size:.72rem;font-weight:700;letter-spacing:.12em;text-transform:uppercase;color:#0a0a0a;background:#fff;border:2px solid #0a0a0a;border-radius:0;padding:7px 12px;cursor:pointer}
button:hover{background:#d8ff3e}
button[aria-pressed="true"]{background:#0a0a0a;color:#f7f7f4;border-color:#0a0a0a}
button.copy{padding:6px 10px;font-size:.68rem}
button:focus-visible,a:focus-visible{outline:3px solid #0a0a0a;outline-offset:2px}
@media(max-width:650px){.hero{display:block}.grid{grid-template-columns:1fr}.actions{margin-top:12px}.healthline{font-size:2.2rem}}
</style></head><body><main>
{{define "scanning"}}<section class="panel"><h2>Health</h2><p class="healthline meta">Scanning…</p><p class="meta">Reading the project, the developer tools and the listening ports. Results appear as soon as the scan finishes.</p></section>{{end}}
<div class="hero"><div><h1>DevDoctor <span class="meta">v` + Version + `</span></h1><p class="sub">Local-first developer diagnostics · {{.Result.System.OS}} · {{.Result.System.Architecture}}</p><p class="meta">Scanning {{.Root}}</p></div>
<div class="actions"><button type="button" id="rescan" title="Scan again. Nothing on disk or on the machine is changed.">Rescan</button><button type="button" id="copy-report" title="Copy the same text the command line prints. Nothing is changed.">Copy report</button><a href="/api/report">JSON API</a></div></div>
<div id="report" aria-live="polite" data-scanning="{{.Scanning}}">{{if .Scanning}}{{template "scanning" .}}{{else}}{{template "report" .}}{{end}}</div>
<noscript><p class="meta">Results need JavaScript. <a href="?scan=1">Load the finished report</a> instead.</p></noscript>
<template id="scanning-state">{{template "scanning" .}}</template>
<template id="failure-state"><section class="panel"><h2>Health</h2><p class="healthline warn">Report unavailable</p><p class="meta">The project could not be scanned. Press Rescan to try again.</p></section></template>
{{define "report"}}<section class="panel"><h2>Health</h2><p class="healthline {{if .Summary.Errors}}error{{else if .Summary.Warnings}}warn{{end}}">{{.Health}}</p><p class="meta">{{.InfoNote}}</p>{{if .Suppressed}}<p class="meta">Suppressed by .devdoctorignore: {{.Suppressed}}</p>{{end}}</section>
<section class="grid"><div class="card"><div class="number info">{{.Summary.Info}}</div><div class="meta">Information</div></div><div class="card"><div class="number {{if .Summary.Warnings}}warn{{end}}">{{.Summary.Warnings}}</div><div class="meta">Warnings</div></div><div class="card"><div class="number {{if .Summary.Errors}}error{{end}}">{{.Summary.Errors}}</div><div class="meta">Errors</div></div></section>
<section class="panel"><h2>Diagnosis</h2>
<div class="filters" role="group" aria-label="Filter diagnostics">{{range .Filters}}<button type="button" class="chip" data-filter="{{.Key}}" aria-pressed="false">{{.Label}}</button>{{end}}</div>
<p class="meta" id="filter-count" aria-live="polite"></p>
{{range .Diagnostics}}<article class="diag {{.Severity}}" data-category="{{.CategoryKey}}" data-severity="{{.Severity}}"><strong>{{.ID}} · {{.Title}}</strong> <span class="meta">{{.Category}}</span><p>{{.Description}}</p><p class="meta">Evidence: {{.Evidence}}</p>{{if .Explanation}}<details><summary>How this was decided</summary><p>{{.Explanation}}</p></details>{{end}}{{if .SuggestedFix}}<div class="fixrow"><code class="fix">{{.SuggestedFix}}</code><button type="button" class="copy" data-copy="{{.SuggestedFix}}" aria-label="Copy suggested fix for {{.ID}}">Copy fix</button></div>{{end}}</article>{{else}}<p class="meta" id="empty-all">No diagnostics. Your project looks healthy.</p>{{end}}
<p class="meta" id="filter-empty" hidden>No diagnostics match this filter.</p>
<p class="meta" id="copy-status" role="status" aria-live="polite"></p>
</section>
<section class="panel"><h2>Developer tools</h2><ul>{{range .Result.Tools}}<li><strong>{{.Tool.Name}}</strong> — {{.Status}}{{if .Version}} <span class="meta">{{.Version}}</span>{{end}}</li>{{else}}<li class="meta">No tools required by this project.</li>{{end}}</ul></section>
<section class="panel"><h2>Project facts</h2><ul>{{range .Result.Report.Facts}}<li><strong>{{.Label}}</strong>{{if .Detail}} <span class="meta">— {{.Detail}}</span>{{end}}</li>{{else}}<li class="meta">No facts detected.</li>{{end}}</ul></section>
<section class="panel"><h2>Text report</h2><p class="meta">The same report the command line prints, including each rule's reasoning. Copy it when you ask for help.</p><details><summary>Show plain text</summary><pre class="report-text" id="report-text">{{.ReportText}}</pre></details><p class="meta" id="report-copy-status" role="status" aria-live="polite"></p></section>{{end}}
</main>
<script>
(function () {
  var report = document.getElementById('report');
  var rescan = document.getElementById('rescan');
  var scanTemplate = document.getElementById('scanning-state');
  var failureTemplate = document.getElementById('failure-state');
  if (!report) { return; }

  var busy = false;

  function matches(el, filter) {
    if (filter === 'all') { return true; }
    if (filter === 'warnings') { return el.getAttribute('data-severity') === 'warning'; }
    if (filter === 'information') { return el.getAttribute('data-severity') === 'info'; }
    return el.getAttribute('data-category') === filter;
  }

  function apply(filter) {
    var chips = report.querySelectorAll('button.chip');
    var items = report.querySelectorAll('article.diag[data-category]');
    var count = document.getElementById('filter-count');
    var noMatch = document.getElementById('filter-empty');
    var emptyAll = document.getElementById('empty-all');
    var shown = 0;
    for (var i = 0; i < items.length; i++) {
      var ok = matches(items[i], filter);
      items[i].hidden = !ok;
      if (ok) { shown++; }
    }
    for (var j = 0; j < chips.length; j++) {
      var on = chips[j].getAttribute('data-filter') === filter;
      chips[j].setAttribute('aria-pressed', on ? 'true' : 'false');
    }
    if (count) {
      count.textContent = items.length === 0
        ? 'No diagnostics to filter.'
        : 'Showing ' + shown + ' of ' + items.length + ' diagnostics.';
    }
    if (noMatch) { noMatch.hidden = !(items.length > 0 && shown === 0); }
    if (emptyAll) { emptyAll.hidden = items.length > 0; }
  }

  function bindFilters() {
    var chips = report.querySelectorAll('button.chip');
    for (var c = 0; c < chips.length; c++) {
      chips[c].addEventListener('click', function () {
        apply(this.getAttribute('data-filter'));
      });
    }
    apply('all');
  }

  function selectFix(button) {
    var row = button.parentNode;
    var target = row ? row.querySelector('.fix') : null;
    if (!target || !window.getSelection) { return false; }
    var range = document.createRange();
    range.selectNodeContents(target);
    var selection = window.getSelection();
    if (!selection) { return false; }
    selection.removeAllRanges();
    selection.addRange(range);
    return true;
  }

  function flash(button, text) {
    if (!button.getAttribute('data-label')) {
      button.setAttribute('data-label', button.textContent);
    }
    button.textContent = text;
    window.setTimeout(function () {
      button.textContent = button.getAttribute('data-label');
    }, 2000);
  }

  function announce(text) {
    var copyStatus = document.getElementById('copy-status');
    if (copyStatus) { copyStatus.textContent = text; }
  }

  function bindCopyButtons() {
    var copies = report.querySelectorAll('button.copy');
    for (var k = 0; k < copies.length; k++) {
      copies[k].addEventListener('click', function () {
        var button = this;
        var text = button.getAttribute('data-copy');
        if (!text) { return; }
        function fallback() {
          if (selectFix(button)) {
            flash(button, 'Selected');
            announce('Clipboard unavailable. The fix text is selected; press Ctrl+C or Cmd+C.');
          } else {
            flash(button, 'Copy failed');
            announce('Could not copy the suggested fix. Select the text and copy it manually.');
          }
        }
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(text).then(function () {
            flash(button, 'Copied');
            announce('Copied suggested fix. DevDoctor never runs it for you.');
          }, fallback);
        } else {
          fallback();
        }
      });
    }
  }

  function enhance() {
    bindFilters();
    bindCopyButtons();
  }

  // bindCopyReport is bound once: the button lives in the header, which a
  // rescan does not replace, so binding it inside enhance would stack handlers.
  function bindCopyReport() {
    var button = document.getElementById('copy-report');
    if (!button) { return; }
    button.addEventListener('click', function () {
      var pre = document.getElementById('report-text');
      var text = pre ? pre.textContent : '';
      if (!text) { return; }
      function announce(text) {
        var status = document.getElementById('report-copy-status');
        if (status) { status.textContent = text; }
      }
      function fallback() {
        if (!pre || !window.getSelection) {
          flash(button, 'Copy failed');
          announce('Could not copy the report.');
          return;
        }
        if (pre.parentNode && pre.parentNode.tagName === 'DETAILS') {
          pre.parentNode.open = true;
        }
        var range = document.createRange();
        range.selectNodeContents(pre);
        var selection = window.getSelection();
        if (!selection) {
          flash(button, 'Copy failed');
          announce('Could not copy the report.');
          return;
        }
        selection.removeAllRanges();
        selection.addRange(range);
        flash(button, 'Selected');
        announce('Clipboard unavailable. The report text is selected; press Ctrl+C or Cmd+C.');
      }
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(function () {
          flash(button, 'Copied');
          announce('Report copied as plain text.');
        }, fallback);
      } else {
        fallback();
      }
    });
  }

  function refresh() {
    if (busy) { return; }
    busy = true;
    if (scanTemplate && scanTemplate.content) {
      report.replaceChildren(document.importNode(scanTemplate.content, true));
    }
    report.setAttribute('data-scanning', 'true');
    if (rescan) { rescan.disabled = true; }
    fetch('/report')
      .then(function (response) {
        if (!response.ok) { throw new Error('HTTP ' + response.status); }
        return response.text();
      })
      .then(function (markup) {
        var parsed = new DOMParser().parseFromString(markup, 'text/html');
        var nodes = [];
        for (var i = 0; i < parsed.body.childNodes.length; i++) {
          nodes.push(document.importNode(parsed.body.childNodes[i], true));
        }
        report.replaceChildren.apply(report, nodes);
        enhance();
      })
      .catch(function () {
        if (failureTemplate && failureTemplate.content) {
          report.replaceChildren(document.importNode(failureTemplate.content, true));
        }
      })
      .finally(function () {
        busy = false;
        report.removeAttribute('data-scanning');
        if (rescan) { rescan.disabled = false; }
      });
  }

  bindCopyReport();
  enhance();
  if (rescan) { rescan.addEventListener('click', refresh); }
  if (report.getAttribute('data-scanning') === 'true') { refresh(); }
}());
</script>
</body></html>`

// dashboardTemplate is the page and its named parts, parsed once at startup.
// Parsing panics on a malformed template, which is a programming error in
// DevDoctor's own source rather than something a project can trigger.
var dashboardTemplate = template.Must(template.New("page").Parse(dashboardPageHTML))

// renderDashboard is used by tests to verify that templates remain safe to
// render even when facts or diagnostics contain HTML-looking project text.
func renderDashboard(res result) (string, error) {
	var out bytes.Buffer
	if err := dashboardTemplate.ExecuteTemplate(&out, "page", newDashboardView(res)); err != nil {
		return "", fmt.Errorf("render dashboard: %w", err)
	}
	return out.String(), nil
}
