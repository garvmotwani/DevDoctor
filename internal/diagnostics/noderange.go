package diagnostics

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// npm's engines.node syntax is large (wildcards, ||, hyphen ranges, x-ranges,
// prerelease flags). DevDoctor deliberately understands only the shapes a
// project needs to state a practical Node.js requirement:
//
//	20            any Node.js 20.x
//	20.11         any Node.js 20.11.x
//	20.11.0       exactly 20.11.0
//	>=20          Node.js 20 or newer
//	>=20 <23      Node.js 20 up to, but not including, 23
//	^20.0.0       Node.js 20.x (at least 20.0.0, below 21.0.0)
//	~20.11.0      Node.js 20.11.x (at least 20.11.0, below 20.12.0)
//
// Space-separated conditions are combined with AND, as npm does. Anything
// else is reported as unsupported (NODE-002) instead of guessed at: claiming
// a mismatch for a range we did not really evaluate would be a false
// accusation, and claiming a match would be a false reassurance.
//
// A prerelease or build suffix on the *installed* version is ignored, so
// "21.0.0-rc.1" compares as 21.0.0. This is a "do the numbers fit" check,
// not a package resolver.

// nodeVersion is a numeric major.minor.patch triple.
type nodeVersion struct {
	major, minor, patch int
}

func compareNodeVersions(a, b nodeVersion) int {
	if a.major != b.major {
		return compareInts(a.major, b.major)
	}
	if a.minor != b.minor {
		return compareInts(a.minor, b.minor)
	}
	return compareInts(a.patch, b.patch)
}

// compareInts is a tiny three-way comparison for the version comparison
// above; Go 1.21's cmp.Compare would work too but this keeps the package's
// imports minimal and obvious.
func compareInts(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

type nodeConstraintKind int

const (
	nodeMajorMatch nodeConstraintKind = iota // "20", "20.11", "20.11.0"
	nodeAtLeast                              // ">=20"
	nodeBelow                                // "<23"
	nodeCaret                                // "^20.0.0"
	nodeTilde                                // "~20.11.0"
)

// nodeConstraint is one condition. parts records how many version components
// the author wrote, which is what makes "20" mean "any 20.x" while "20.11.0"
// means exactly that release.
type nodeConstraint struct {
	kind    nodeConstraintKind
	version nodeVersion
	parts   int
}

func (c nodeConstraint) satisfiedBy(v nodeVersion) bool {
	switch c.kind {
	case nodeMajorMatch:
		return versionHasPrefix(v, c.version, c.parts)
	case nodeAtLeast:
		return compareNodeVersions(v, c.version) >= 0
	case nodeBelow:
		return compareNodeVersions(v, c.version) < 0
	case nodeCaret:
		return v.major == c.version.major && compareNodeVersions(v, c.version) >= 0
	case nodeTilde:
		if c.parts < 2 {
			// "~20" names no minor version, so it behaves like "^20".
			return v.major == c.version.major && compareNodeVersions(v, c.version) >= 0
		}
		return v.major == c.version.major && v.minor == c.version.minor &&
			compareNodeVersions(v, c.version) >= 0
	}
	return false
}

// versionHasPrefix compares only the components the author actually wrote.
func versionHasPrefix(v, want nodeVersion, parts int) bool {
	if v.major != want.major {
		return false
	}
	if parts >= 2 && v.minor != want.minor {
		return false
	}
	if parts >= 3 && v.patch != want.patch {
		return false
	}
	return true
}

// nodeRequirement is a parsed engines.node value: every condition must hold.
type nodeRequirement struct {
	constraints []nodeConstraint
}

// satisfiedBy reports whether an installed version meets every condition.
func (r nodeRequirement) satisfiedBy(v nodeVersion) bool {
	if len(r.constraints) == 0 {
		return false
	}
	for _, c := range r.constraints {
		if !c.satisfiedBy(v) {
			return false
		}
	}
	return true
}

// parseNodeRequirement parses the supported subset above. Any other shape
// returns an error, which callers turn into an informational diagnostic.
func parseNodeRequirement(s string) (nodeRequirement, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return nodeRequirement{}, errors.New("empty requirement")
	}
	req := nodeRequirement{constraints: make([]nodeConstraint, 0, len(fields))}
	for _, field := range fields {
		c, err := parseNodeConstraint(field)
		if err != nil {
			return nodeRequirement{}, err
		}
		req.constraints = append(req.constraints, c)
	}
	return req, nil
}

func parseNodeConstraint(field string) (nodeConstraint, error) {
	kind := nodeMajorMatch
	literal := field

	switch {
	case strings.HasPrefix(field, ">="):
		kind, literal = nodeAtLeast, field[2:]
	case strings.HasPrefix(field, "<"):
		kind, literal = nodeBelow, field[1:]
	case strings.HasPrefix(field, "^"):
		kind, literal = nodeCaret, field[1:]
	case strings.HasPrefix(field, "~"):
		kind, literal = nodeTilde, field[1:]
	case strings.ContainsAny(field, "> =^~*|x"):
		// Operators and wildcards we deliberately do not evaluate.
		return nodeConstraint{}, fmt.Errorf("unsupported range syntax %q", field)
	}

	v, parts, err := parseNodeVersion(literal)
	if err != nil {
		return nodeConstraint{}, fmt.Errorf("unsupported version %q: %w", literal, err)
	}
	return nodeConstraint{kind: kind, version: v, parts: parts}, nil
}

// parseNodeVersion reads one to three dot-separated numbers. Wildcards,
// tags and partial ranges are rejected rather than guessed at.
func parseNodeVersion(s string) (nodeVersion, int, error) {
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return nodeVersion{}, 0, fmt.Errorf("%q has more than three components", s)
	}
	var nums [3]int
	for i, part := range parts {
		if part == "" {
			return nodeVersion{}, 0, fmt.Errorf("%q has an empty component", s)
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return nodeVersion{}, 0, fmt.Errorf("%q is not numeric", s)
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return nodeVersion{}, 0, fmt.Errorf("%q is not numeric", s)
		}
		nums[i] = n
	}
	return nodeVersion{major: nums[0], minor: nums[1], patch: nums[2]}, len(parts), nil
}

// parseInstalledNodeVersion normalizes what "node --version" prints, such as
// "v20.11.0". A prerelease or build suffix is dropped: the check answers
// whether the numbers fit the declared range.
func parseInstalledNodeVersion(s string) (nodeVersion, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	v, _, err := parseNodeVersion(s)
	if err != nil {
		return nodeVersion{}, err
	}
	return v, nil
}
