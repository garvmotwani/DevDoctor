package diagnostics

import (
	"fmt"
	"strings"

	"github.com/garvmotwani/DevDoctor/internal/project"
)

// The Node.js rules below read evidence that the scanner already collected:
// script names from package.json and the installed Node.js version from the
// tool check. No rule opens a file, runs a command or contacts anything.

// declaredNodeEngine returns the package.json engines.node requirement, or ""
// when the manifest is absent, invalid, or says nothing about Node.js.
func declaredNodeEngine(rep project.Report) string {
	if rep.Package == nil {
		return ""
	}
	return strings.TrimSpace(rep.Package.NodeEngine)
}

// supportedNodeRangeDocs is quoted in NODE-002 and in the README, so the
// user always sees exactly which shapes DevDoctor evaluates.
const supportedNodeRangeDocs = "20, 20.11.0, >=20, >=20 <23, ^20.0.0, ~20.11.0"

// unsupportedNodeRange implements NODE-002: engines.node is declared in a
// shape this tool does not evaluate. Informational on purpose — the project is
// not necessarily wrong, DevDoctor simply refuses to guess.
func unsupportedNodeRange(rep project.Report) []Diagnostic {
	engine := declaredNodeEngine(rep)
	if engine == "" {
		return nil
	}
	if _, err := parseNodeRequirement(engine); err == nil {
		return nil
	}
	return []Diagnostic{{
		ID: "NODE-002",
		Explanation: "engines.node is read as text and matched against the documented shapes. " +
			"Anything with ||, wildcards, tags or hyphen ranges fails to parse, and a value that fails to parse produces no claim in either direction.",
		Severity: SeverityInfo,
		Title:    "Node.js engine requirement format not evaluated",
		Description: "package.json declares an engines.node range that DevDoctor does not evaluate, " +
			"so it is not claiming whether the installed Node.js satisfies it. Only a small, " +
			"documented subset of npm range syntax is understood, and guessing at the rest would " +
			"produce false warnings.",
		Evidence: fmt.Sprintf("engines.node is %q; supported forms are: %s.", engine, supportedNodeRangeDocs),
		// No SuggestedFix: the correct range is the author's decision.
	}}
}

// nodeVersionMismatch implements NODE-001: a supported requirement that the
// installed Node.js does not meet. When Node is missing, its version was not
// readable, or the range is unsupported, the rule stays silent — a warning is
// only justified by evidence we actually have.
func nodeVersionMismatch(rep project.Report) []Diagnostic {
	engine := declaredNodeEngine(rep)
	if engine == "" || rep.NodeVersion == "" {
		return nil
	}
	requirement, err := parseNodeRequirement(engine)
	if err != nil {
		return nil // NODE-002 reports this instead.
	}
	installed, err := parseInstalledNodeVersion(rep.NodeVersion)
	if err != nil {
		return nil // An unreadable version is not a version conflict.
	}
	if requirement.satisfiedBy(installed) {
		return nil
	}
	return []Diagnostic{{
		ID: "NODE-001",
		Explanation: "The rule compares the declared range with the version the tool check read from node --version, using numbers only and ignoring prerelease suffixes. " +
			"It stays silent when Node is absent, its version is unreadable, or the range is a shape it does not evaluate, so a warning always rests on two known values.",
		Severity: SeverityWarning,
		Title:    "Installed Node.js does not match package.json",
		Description: fmt.Sprintf("package.json requires Node.js %s, but the installed Node.js is %s. "+
			"Package managers and build tools may refuse to install or run on this version. "+
			"DevDoctor only compares versions; it does not change your Node.js installation.", engine, rep.NodeVersion),
		Evidence: fmt.Sprintf("engines.node declares %q; the Node.js on PATH reports %s.", engine, rep.NodeVersion),
		// No SuggestedFix: switching Node versions is environment-specific.
	}}
}

// missingRunnableScripts implements SCRIPT-001: a parsed package.json with
// none of the conventional entry points. Warning, because there is no obvious
// command to start or verify the project — but not an error, since libraries
// legitimately ship without these.
func missingRunnableScripts(rep project.Report) []Diagnostic {
	if rep.Package == nil || len(rep.Package.CommonScripts()) > 0 {
		return nil
	}
	evidence := "package.json declares no scripts."
	if names := rep.Package.Scripts; len(names) > 0 {
		evidence = fmt.Sprintf("package.json declares scripts (%s); none of dev, start, build or test is among them.",
			strings.Join(names, ", "))
	}
	return []Diagnostic{{
		ID: "SCRIPT-001",
		Explanation: "Script names are read from package.json; command bodies are not. " +
			"The rule checks only the conventional names dev, start, build and test, so a project started by some other script name looks bare to it.",
		Severity: SeverityWarning,
		Title:    "No common runnable scripts in package.json",
		Description: "DevDoctor found none of the dev, start, build or test scripts. " +
			"Those names are what people and tooling look for to run or verify a project, " +
			"so there may be no obvious command to start it. Libraries can be like this " +
			"intentionally, which is why nothing here is treated as broken.",
		Evidence: evidence,
		// No SuggestedFix: naming a script would mean inventing the
		// project's entry point.
	}}
}

// buildWithoutTest implements SCRIPT-002: a build step with no verification
// step. Informational, because tests may live outside package.json.
func buildWithoutTest(rep project.Report) []Diagnostic {
	if rep.Package == nil || !rep.Package.HasScript("build") || rep.Package.HasScript("test") {
		return nil
	}
	return []Diagnostic{{
		ID: "SCRIPT-002",
		Explanation: "Both facts come from script names alone. " +
			"A test suite living in CI, a separate workspace or another runner is invisible to this check, which is why it is information and names no framework.",
		Severity: SeverityInfo,
		Title:    "Build script without a test script",
		Description: "package.json declares a build script but no test script. " +
			"Tests may live elsewhere (a separate runner, CI or a workspace), so this is " +
			"reported as information rather than a problem.",
		Evidence: `package.json declares "build"; no "test" script was found.`,
		// No SuggestedFix: choosing a test framework would be a guess.
	}}
}
