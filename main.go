// Command devdoctor reports environment and project problems.
//
// The pipeline is: parse arguments → collect evidence → run rules →
// render (text or JSON) → exit with a code that reflects the result.
// Each step lives in its own small function so tests can exercise them
// without a real machine, and so the diagnostics package stays the
// only place that decides what counts as a problem.
package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/garvmotwani/DevDoctor/internal/diagnostics"
	"github.com/garvmotwani/DevDoctor/internal/process"
	"github.com/garvmotwani/DevDoctor/internal/project"
	"github.com/garvmotwani/DevDoctor/internal/system"
	"github.com/garvmotwani/DevDoctor/internal/tools"
)

// Version is the single source of truth for the reported version, used by the
// text header, `--version` and the JSON document. It is a variable rather than
// a constant so a release build can pin it from the tag:
//
//	go build -ldflags "-X main.Version=0.2.0" .
//
// A plain `go build` keeps the value below.
var Version = "0.1"

// Documented exit codes. Keeping them named makes the mapping in
// exitCodeFor read like the README instead of like magic numbers.
const (
	exitOK       = 0 // scan completed, nothing to fix
	exitProblems = 1 // scan completed, at least one warning or error
	exitFailure  = 2 // bad usage, bad path, or the scan itself failed
)

// result is everything one run gathered, ready to be rendered. Both
// renderers read from this value and nothing else, so text and JSON
// can never disagree.
type result struct {
	System      system.Info
	Tools       []tools.Result
	Report      project.Report
	Ports       process.Snapshot
	Diagnostics []diagnostics.Diagnostic

	// Suppressed names the rule IDs .devdoctorignore actually removed. They
	// stay in the result so every renderer can say that something was left
	// out, rather than quietly showing a shorter list.
	Suppressed []string
}

// checkTools is a variable so tests can capture rendering and exit
// codes without spawning real version commands. It takes the list the
// project asked for, so a scan never runs a version command whose answer
// no part of the report could use.
var checkTools = func(list []tools.Tool) []tools.Result {
	return tools.CheckAll(list, 3*time.Second)
}

// checkPorts is a variable for the same reason: tests must not depend
// on which ports happen to be busy on the machine running them.
var checkPorts = func() process.Snapshot {
	return process.SnapshotOf(process.DevPorts)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is the whole program as a function of its arguments and output
// streams. Returning the exit code instead of calling os.Exit keeps
// every outcome testable.
func run(args []string, stdout, stderr io.Writer) int {
	opts, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "devdoctor: %v\n\n%s", err, usageText)
		return exitFailure
	}
	if opts.help {
		fmt.Fprint(stdout, usageText)
		return exitOK
	}
	if opts.version {
		// Answered before the path is resolved, so it works from any
		// directory and costs no disk or process work.
		fmt.Fprintf(stdout, "DevDoctor v%s\n", Version)
		return exitOK
	}

	root, err := resolveRoot(opts.dir)
	if err != nil {
		fmt.Fprintf(stderr, "devdoctor: %v\n", err)
		return exitFailure
	}
	if opts.serve {
		if err := serveDashboard(root, func(addr string) {
			fmt.Fprintf(stdout, "DevDoctor dashboard: http://%s\nScanning: %s\nPress Ctrl+C to stop.\n", addr, root)
		}); err != nil {
			fmt.Fprintf(stderr, "devdoctor: dashboard stopped: %v\n", err)
			return exitFailure
		}
		return exitOK
	}

	res, err := collect(root)
	if err != nil {
		fmt.Fprintf(stderr, "devdoctor: %v\n", err)
		return exitFailure
	}

	switch opts.format {
	case formatGitHub:
		renderGitHub(stdout, res)
	case formatJSON:
		if err := renderJSON(stdout, res); err != nil {
			fmt.Fprintf(stderr, "devdoctor: could not write JSON: %v\n", err)
			return exitFailure
		}
	default:
		renderHumanWith(stdout, res, opts.explain)
	}

	return exitCodeFor(res.Diagnostics, opts.failOn)
}

// installedVersion returns the version reported by one tool check, or "" when
// that tool is absent or its version was not understood. The empty string is
// meaningful: rules must not warn about a mismatch they cannot prove.
func installedVersion(results []tools.Result, command string) string {
	for _, r := range results {
		if r.Tool.Command == command && r.Status == tools.StatusOK {
			return r.Version
		}
	}
	return ""
}

// installedNodeVersion reports the Node.js version from tool evidence.
func installedNodeVersion(results []tools.Result) string {
	return installedVersion(results, "node")
}

// installedGoVersion reports the Go version from tool evidence.
func installedGoVersion(results []tools.Result) string {
	return installedVersion(results, "go")
}

// requiredTools selects the tool checks the project's own files call for.
//
// Checking every tool DevDoctor knows about reported Docker and Python on a
// project that used neither, and spent time on version commands whose answers
// no rule could use. Selection is evidence-based: a marker file a tool is
// responsible for puts that tool on the list, and a marker's absence keeps it
// off. A selected tool is still checked when it is missing, because "Node.js —
// not found" is exactly the problem the user needs to see.
func requiredTools(rep project.Report) []tools.Tool {
	needed := make(map[string]bool, len(tools.Defaults()))

	// A Git working tree needs the Git client: without it the repository
	// cannot be inspected, committed to or cloned.
	if rep.Present[".git"] {
		needed["Git"] = true
	}

	// Any Node.js marker means the JavaScript toolchain is required.
	if rep.Present["package.json"] || rep.Present["node_modules"] ||
		rep.Present["package-lock.json"] || rep.Present["npm-shrinkwrap.json"] ||
		rep.Present["pnpm-lock.yaml"] || rep.Present["yarn.lock"] || rep.Present["bun.lockb"] {
		needed["Node.js"] = true
		// npm ships with Node, so it is required unless a lockfile names a
		// different manager. With no lockfile at all, npm is the default the
		// project has not replaced.
		managers := rep.PackageManagers()
		if len(managers) == 0 {
			needed["npm"] = true
		}
		for _, manager := range managers {
			if manager == "npm" {
				needed["npm"] = true
			}
		}
	}

	// Python projects need Python, plus pip for the requirements.txt and
	// virtual-environment workflow. Poetry and Pipenv bring their own
	// installers, which DevDoctor does not check, so pip stays off there.
	if rep.Present["requirements.txt"] || rep.Present["pyproject.toml"] || rep.Present["setup.py"] ||
		rep.Present["Pipfile"] || rep.Present["poetry.lock"] || rep.Present[".venv"] || rep.Present["venv"] {
		needed["Python"] = true
		if !rep.Present["Pipfile"] && !rep.Present["poetry.lock"] {
			needed["pip"] = true
		}
	}

	// Go sources without a module still need the toolchain on PATH, which is
	// why GoFiles counts as evidence alongside go.mod.
	if rep.Present["go.mod"] || rep.GoFiles > 0 {
		needed["Go"] = true
	}

	if rep.Present["Dockerfile"] || rep.Present["docker-compose.yml"] ||
		rep.Present["compose.yml"] || rep.Present["compose.yaml"] {
		needed["Docker"] = true
	}

	list := tools.Defaults()
	out := make([]tools.Tool, 0, len(list))
	for _, tool := range list {
		if needed[tool.Name] {
			out = append(out, tool)
		}
	}
	return out
}

// collect gathers machine and project evidence and runs the rules.
// Rules are pure functions over the collected evidence, so nothing
// here touches the disk a second time.
//
// Project rules and port rules have different inputs, so they are run
// by two small engines and concatenated in a fixed order: project
// problems first, then machine observations.
func collect(root string) (result, error) {
	rep, err := project.ScanPath(root)
	if err != nil {
		return result{}, err
	}
	foundTools := checkTools(requiredTools(rep))
	// The installed Node.js version is tool evidence, so it joins the
	// project report before rules run. Rules then compare it with
	// package.json without executing anything themselves.
	rep.NodeVersion = installedNodeVersion(foundTools)
	rep.GoVersion = installedGoVersion(foundTools)
	ports := checkPorts()

	found := diagnostics.Run(rep, diagnostics.DefaultRules())
	// The tool checks are themselves project evidence: the list was chosen from
	// the project's marker files, so a missing required tool belongs in the
	// diagnosis rather than only in the tools panel.
	found = append(found, diagnostics.RunTools(foundTools, diagnostics.ToolRules())...)
	found = append(found, diagnostics.RunPorts(ports, diagnostics.PortRules())...)
	// Cross rules read both halves: a project fact plus what the machine is
	// actually listening on. They run last so their notes sit after the
	// per-half observations they depend on.
	found = append(found, diagnostics.RunCross(rep, ports, diagnostics.CrossRules())...)
	// Suppression is applied last, to the complete list, so a rule cannot
	// escape it by running in a later engine.
	found, suppressed := diagnostics.Suppress(found, rep.Suppressed)

	return result{
		System:      system.GetInfo(),
		Tools:       foundTools,
		Report:      rep,
		Ports:       ports,
		Diagnostics: found,
		Suppressed:  suppressed,
	}, nil
}
