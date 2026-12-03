package diagnostics

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/garvmotwani/DevDoctor/internal/project"
)

// The go directive in go.mod names a language version ("go 1.22"), not a
// range. It is a minimum: a toolchain older than the declared version refuses
// to build the module unless it downloads the declared toolchain, which many
// environments do not allow. DevDoctor compares the numbers and reports the
// mismatch; it never changes an installation.
//
// Only plain numeric versions are compared. A suffix such as "1.24rc1" is not
// evaluated, because guessing what a release candidate satisfies would produce
// a warning we cannot defend.

// goVersion is a numeric major.minor.patch triple.
type goVersion struct {
	major, minor, patch int
}

func compareGoVersions(a, b goVersion) int {
	if a.major != b.major {
		return compareInts(a.major, b.major)
	}
	if a.minor != b.minor {
		return compareInts(a.minor, b.minor)
	}
	return compareInts(a.patch, b.patch)
}

// parseGoVersion reads one to three dot-separated numbers, as written in either
// a go directive ("1.22") or `go version` output ("1.27.0").
func parseGoVersion(s string) (goVersion, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return goVersion{}, fmt.Errorf("empty version")
	}
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return goVersion{}, fmt.Errorf("%q has more than three components", s)
	}
	var nums [3]int
	for i, part := range parts {
		if part == "" {
			return goVersion{}, fmt.Errorf("%q has an empty component", s)
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return goVersion{}, fmt.Errorf("%q is not numeric", s)
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return goVersion{}, fmt.Errorf("%q is not numeric", s)
		}
		nums[i] = n
	}
	return goVersion{major: nums[0], minor: nums[1], patch: nums[2]}, nil
}

// goToolchainOlderThanModule implements GO-001: go.mod requires a newer Go than
// the one on PATH. Warning, because `go build`, `go test` and `go run` fail (or
// try to download a toolchain) before the project starts.
func goToolchainOlderThanModule(rep project.Report) []Diagnostic {
	if rep.GoModule == nil {
		return nil
	}
	declared := strings.TrimSpace(rep.GoModule.Version)
	if declared == "" || rep.GoVersion == "" {
		return nil
	}
	required, err := parseGoVersion(declared)
	if err != nil {
		return nil
	}
	installed, err := parseGoVersion(rep.GoVersion)
	if err != nil {
		return nil
	}
	if compareGoVersions(installed, required) >= 0 {
		return nil
	}
	return []Diagnostic{{
		ID: "GO-001",
		Explanation: "go.mod's go directive is parsed as a numeric version and compared with the version reported by go version. " +
			"Both must be plain numbers: a directive like 1.24rc1 is skipped rather than guessed at, and an installed Go newer than the declaration always satisfies it.",
		Severity: SeverityWarning,
		Title:    "Installed Go is older than go.mod requires",
		Description: fmt.Sprintf("go.mod declares Go %s, but the Go on PATH is %s. "+
			"Go refuses to build a module that requires a newer language version unless it can download "+
			"that toolchain, so `go build`, `go test` and `go run` may fail. "+
			"DevDoctor only compares versions; it does not change your Go installation.", declared, rep.GoVersion),
		Evidence: fmt.Sprintf("go.mod declares %q; the Go toolchain on PATH reports %s.", declared, rep.GoVersion),
		// No SuggestedFix: installing a toolchain is environment-specific.
	}}
}

// goModuleWithoutSum implements GO-003: go.mod requires at least one module
// but go.sum is absent.
//
// Warning, because Go verifies downloaded modules against go.sum and refuses to
// build with "missing go.sum entry" once the module cache is cold — the exact
// situation a fresh clone or a CI container is in. The rule stays silent for a
// module with no requirements (nothing to record) and for a vendored module,
// which builds from vendor/modules.txt and never consults go.sum.
func goModuleWithoutSum(rep project.Report) []Diagnostic {
	if rep.GoModule == nil || !rep.GoModule.Requires {
		return nil
	}
	if rep.Present["go.sum"] || rep.Present["vendor"] {
		return nil
	}
	return []Diagnostic{{
		ID: "GO-003",
		Explanation: "The rule reads go.mod only far enough to see that a require directive names a module, and then checks whether go.sum exists. " +
			"It never reads go.sum's contents, never runs go, and cannot tell a complete checksum file from an incomplete one; " +
			"a vendored module is skipped because Go builds it from vendor/modules.txt without consulting go.sum at all.",
		Severity: SeverityWarning,
		Title:    "go.sum is missing",
		Description: "go.mod requires one or more modules, but there is no go.sum at the module root. " +
			"Go records module checksums there and refuses to build once it needs a module whose checksum is unrecorded, " +
			"so a fresh clone or a CI container can fail with \"missing go.sum entry\" even though the project builds on a " +
			"machine with a warm module cache. DevDoctor does not write the file.",
		Evidence:     "go.mod declares required modules; go.sum does not exist and no vendor directory is present.",
		SuggestedFix: "go mod tidy",
	}}
}

// goSourcesWithoutModule implements GO-002: .go files at the top level but no
// go.mod. Informational, because loose Go files are legitimate (scratch
// programs, exercise files, a package copied out of a module), while module
// commands in that directory behave differently from what most people expect.
func goSourcesWithoutModule(rep project.Report) []Diagnostic {
	if rep.Present["go.mod"] || rep.GoModule != nil || rep.GoFiles == 0 {
		return nil
	}
	evidence := "go.mod does not exist."
	switch rep.GoFiles {
	case 1:
		evidence = "1 top-level .go file found; go.mod does not exist."
	default:
		evidence = fmt.Sprintf("%d top-level .go files found; go.mod does not exist.", rep.GoFiles)
	}
	return []Diagnostic{{
		ID: "GO-002",
		Explanation: "The rule counts .go files at the top level and checks for go.mod, and looks no deeper. " +
			"A workspace whose modules live in subdirectories without a root go.mod is reported even when that layout is intentional.",
		Severity: SeverityInfo,
		Title:    "Go source files without go.mod",
		Description: "This directory contains .go files but no go.mod, so it is not a Go module. " +
			"Go commands run here may rely on GOPATH-style resolution instead of the module's " +
			"dependencies, which is fine for a scratch program and unexpected for a project.",
		Evidence: evidence,
		// No SuggestedFix: the module path is the author's decision.
	}}
}
