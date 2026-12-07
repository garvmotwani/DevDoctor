package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/garvmotwani/DevDoctor/internal/diagnostics"
	"github.com/garvmotwani/DevDoctor/internal/project"
	"github.com/garvmotwani/DevDoctor/internal/tools"
)

// renderHuman writes the default text report. The layout is unchanged
// from earlier phases on purpose: this is still the output a person
// reads when they just type `devdoctor`.
func renderHuman(w io.Writer, res result) {
	renderHumanWith(w, res, false)
}

// renderHumanWith draws the same report, optionally with each rule's own
// explanation of how it decided. `--explain` is the only caller that asks for
// it: the default report stays short, and the dashboard reveals the same text
// on demand.
func renderHumanWith(w io.Writer, res result, explain bool) {
	fmt.Fprintf(w, "DevDoctor v%s\n", Version)

	fmt.Fprintln(w)
	fmt.Fprintln(w, "SYSTEM")
	fmt.Fprintln(w, "────────────────")
	fmt.Fprintln(w)
	fmt.Fprintf(w, "OS: %s\n", res.System.OS)
	fmt.Fprintf(w, "Architecture: %s\n", res.System.Architecture)

	fmt.Fprintln(w)
	fmt.Fprintln(w, "DEVELOPER TOOLS")
	fmt.Fprintln(w, "────────────────────────────")
	fmt.Fprintln(w)
	if len(res.Tools) == 0 {
		fmt.Fprintln(w, "No tools required by this project.")
	}
	for _, r := range res.Tools {
		switch r.Status {
		case tools.StatusOK:
			fmt.Fprintf(w, "✓ %-8s %s\n", r.Tool.Name, r.Version)
		case tools.StatusNotFound:
			fmt.Fprintf(w, "✗ %-8s Not found\n", r.Tool.Name)
		case tools.StatusError:
			fmt.Fprintf(w, "✗ %-8s Found but could not get version\n", r.Tool.Name)
		}
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, "PROJECT")
	fmt.Fprintln(w, "────────────────────────────")
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Scanning: %s\n", res.Report.Root)
	fmt.Fprintln(w)
	for _, f := range res.Report.Facts {
		if f.Detail != "" {
			fmt.Fprintf(w, "✓ %s — %s\n", f.Label, f.Detail)
		} else {
			fmt.Fprintf(w, "✓ %s\n", f.Label)
		}
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, "DIAGNOSIS")
	fmt.Fprintln(w, "────────────────────────────")
	fmt.Fprintln(w)
	for i, d := range res.Diagnostics {
		fmt.Fprintf(w, "[%d] %s %s\n", i+1, severitySymbol(d.Severity), d.Title)
		fmt.Fprintf(w, "    %s (%s)\n", d.ID, d.Severity)
		fmt.Fprintln(w)
		fmt.Fprintf(w, "    %s\n", d.Description)
		fmt.Fprintln(w)
		fmt.Fprintf(w, "    Evidence: %s\n", d.Evidence)
		if explain && d.Explanation != "" {
			fmt.Fprintln(w)
			fmt.Fprintln(w, "    How this was decided:")
			fmt.Fprintln(w)
			fmt.Fprintf(w, "    %s\n", d.Explanation)
		}
		if d.SuggestedFix != "" {
			fmt.Fprintln(w)
			fmt.Fprintln(w, "    Suggested fix:")
			fmt.Fprintln(w)
			fmt.Fprintf(w, "        %s\n", d.SuggestedFix)
		}
		fmt.Fprintln(w)
	}

	summary := summarize(res.Diagnostics)
	if problems := summary.Warnings + summary.Errors; problems == 0 {
		fmt.Fprintln(w, "No problems found.")
	} else {
		fmt.Fprintf(w, "%s found.\n", plural(problems, "problem"))
	}
	// A suppression shortens the list above, so the report says so. Otherwise
	// a project could look cleaner than the evidence supports.
	if len(res.Suppressed) > 0 {
		fmt.Fprintf(w, "Suppressed by %s: %s.\n", project.SuppressionFile, strings.Join(res.Suppressed, ", "))
	}
}

// severitySymbol maps a Severity to the CLI glyph used for it.
func severitySymbol(s diagnostics.Severity) string {
	switch s {
	case diagnostics.SeverityError:
		return "✗"
	case diagnostics.SeverityWarning:
		return "⚠"
	default:
		return "ℹ"
	}
}

// plural formats counts: 1 "problem", 2 "problems".
func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// jsonSchemaVersion is the version of the JSON document's shape. It is not the
// DevDoctor release — that is Version — and it changes only when a change would
// break a consumer that already parses the document. The promise it makes is
// documented in the README and in the doc comment on jsonReport.
const jsonSchemaVersion = 1

// jsonReport is the machine-readable document.
//
// Fields are declared in the order they appear in the output, and
// every slice is built with make so an empty result encodes as [] and
// not null. Tool paths and tool errors are intentionally absent: they
// describe the local machine, not the project, and are not something a
// consumer needs or a report should leak.
//
// schemaVersion is the compatibility contract for that shape:
//
//   - Additions do not bump it. A new top-level field, a new entry inside a
//     collection, a new diagnostic ID or a new suggested fix may appear at any
//     time in a version 1 document, so a consumer must ignore what it does not
//     recognize.
//   - Existing fields keep their name, JSON type and meaning, collections keep
//     their element shape, and the top-level keys keep this order.
//   - Removing or renaming a field, changing its type, or changing what one of
//     its values means does bump it. Adding a severity beyond info, warning
//     and error is such a change: a consumer's switch would no longer cover
//     every case.
//
// Wording inside titles, descriptions, evidence and explanations is written for
// a person and is not part of the contract.
type jsonReport struct {
	Version       string           `json:"version"`
	SchemaVersion int              `json:"schemaVersion"`
	Root          string           `json:"root"`
	System        jsonSystem       `json:"system"`
	Tools         []jsonTool       `json:"tools"`
	Ports         []jsonPort       `json:"ports"`
	Facts         []jsonFact       `json:"facts"`
	Diagnostics   []jsonDiagnostic `json:"diagnostics"`
	Suppressed    []string         `json:"suppressed"`
	Summary       jsonSummary      `json:"summary"`
}

type jsonSystem struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

type jsonTool struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // "ok", "not_found" or "error"
	Version string `json:"version,omitempty"`
}

type jsonFact struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// jsonPort is one occupied development port. The process name and PID
// are omitted when the operating system would not disclose them, which
// is a normal outcome for other users' processes.
type jsonPort struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Process  string `json:"process,omitempty"`
	PID      int    `json:"pid,omitempty"`
}

type jsonDiagnostic struct {
	ID           string `json:"id"`
	Severity     string `json:"severity"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Explanation  string `json:"explanation"`
	Evidence     string `json:"evidence"`
	SuggestedFix string `json:"suggestedFix"`
}

type jsonSummary struct {
	Info     int `json:"info"`
	Warnings int `json:"warnings"`
	Errors   int `json:"errors"`
}

// renderJSON writes one JSON document describing the same run the
// text renderer would print.
func renderJSON(w io.Writer, res result) error {
	out := jsonReport{
		Version:       Version,
		SchemaVersion: jsonSchemaVersion,
		Root:          res.Report.Root,
		System:        jsonSystem{OS: res.System.OS, Architecture: res.System.Architecture},
		Tools:         make([]jsonTool, 0, len(res.Tools)),
		Ports:         make([]jsonPort, 0, len(res.Ports.Ports)),
		Facts:         make([]jsonFact, 0, len(res.Report.Facts)),
		Diagnostics:   make([]jsonDiagnostic, 0, len(res.Diagnostics)),
		Suppressed:    make([]string, 0, len(res.Suppressed)),
	}

	for _, r := range res.Tools {
		tool := jsonTool{Name: r.Tool.Name, Status: toolStatus(r.Status)}
		if r.Status == tools.StatusOK {
			tool.Version = r.Version
		}
		out.Tools = append(out.Tools, tool)
	}

	for _, p := range res.Ports.Ports {
		out.Ports = append(out.Ports, jsonPort{
			Port:     p.Port,
			Protocol: p.Protocol,
			Process:  p.Process,
			PID:      p.PID,
		})
	}

	for _, f := range res.Report.Facts {
		out.Facts = append(out.Facts, jsonFact{Label: f.Label, Detail: f.Detail})
	}

	for _, d := range res.Diagnostics {
		out.Diagnostics = append(out.Diagnostics, jsonDiagnostic{
			ID:           d.ID,
			Severity:     d.Severity.String(),
			Title:        d.Title,
			Description:  d.Description,
			Explanation:  d.Explanation,
			Evidence:     d.Evidence,
			SuggestedFix: d.SuggestedFix,
		})
	}

	out.Suppressed = append(out.Suppressed, res.Suppressed...)
	out.Summary = summarize(res.Diagnostics)

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	// No HTML escaping: this output targets machines, and escaping
	// stray < or & in user-derived text only makes it harder to read.
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}

// toolStatus maps a tool Status to its stable JSON value.
func toolStatus(s tools.Status) string {
	switch s {
	case tools.StatusOK:
		return "ok"
	case tools.StatusNotFound:
		return "not_found"
	default:
		return "error"
	}
}

// summarize counts diagnostics by severity. The text summary line, the
// JSON counts and the exit code are all derived from this one
// function, so they cannot drift apart.
func summarize(diags []diagnostics.Diagnostic) jsonSummary {
	var s jsonSummary
	for _, d := range diags {
		switch d.Severity {
		case diagnostics.SeverityError:
			s.Errors++
		case diagnostics.SeverityWarning:
			s.Warnings++
		default:
			s.Info++
		}
	}
	return s
}

// exitCodeFor maps the summary and the requested --fail-on level onto the
// documented exit codes. Informational notes alone are not problems, so the
// default still exits 0 for a project whose only findings are notes.
func exitCodeFor(diags []diagnostics.Diagnostic, failOn string) int {
	s := summarize(diags)
	switch failOn {
	case failOnNone:
		return exitOK
	case failOnError:
		if s.Errors > 0 {
			return exitProblems
		}
	case failOnInfo:
		if s.Info+s.Warnings+s.Errors > 0 {
			return exitProblems
		}
	default: // failOnWarning, and the default when the flag was not used
		if s.Warnings+s.Errors > 0 {
			return exitProblems
		}
	}
	return exitOK
}

// renderGitHub writes GitHub Actions workflow commands instead of a report
// for a person. Each diagnostic becomes an annotation in the pull request's
// checks view, where the finding is attached to the change that caused it
// instead of scrolling past in a log. The commands render text only:
// `::error` does not fail a step by itself, and DevDoctor still never runs
// a suggested fix.
func renderGitHub(w io.Writer, res result) {
	for _, d := range res.Diagnostics {
		command := "notice"
		switch d.Severity {
		case diagnostics.SeverityError:
			command = "error"
		case diagnostics.SeverityWarning:
			command = "warning"
		}
		fmt.Fprintf(w, "::%s title=%s::%s\n",
			command,
			githubEscape(d.ID+": "+d.Title),
			githubEscape(d.Description+" Evidence: "+d.Evidence))
	}
	summary := summarize(res.Diagnostics)
	fmt.Fprintf(w, "::notice title=DevDoctor::%s\n", githubEscape(annotationSummary(summary)))
	if len(res.Suppressed) > 0 {
		// The annotations skip suppressed findings, so say so rather than
		// letting the checks view look cleaner than the evidence allows.
		fmt.Fprintf(w, "::notice title=DevDoctor::%s\n", githubEscape(
			"Suppressed by "+project.SuppressionFile+": "+strings.Join(res.Suppressed, ", ")+"."))
	}
}

// annotationSummary is the one summary line the checks view shows.
func annotationSummary(s jsonSummary) string {
	line := healthSummary(s) + "."
	if s.Info > 0 {
		line += " " + infoNote(s.Info) + "."
	}
	return line
}

// githubEscape encodes the three characters GitHub treats specially inside a
// workflow command. A raw newline would end the command and turn project text
// into an instruction of its own, which is exactly why every one is escaped.
func githubEscape(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}
