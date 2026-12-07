// Package tools detects developer tools installed on the machine.
//
// The mechanism is always the same: resolve the command on PATH,
// run it with arguments that make it print its version, parse the
// version out of the output. No shell is involved at any point.
package tools

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"sync"
	"time"
)

// Status is the outcome of checking a single tool.
type Status int

const (
	StatusOK       Status = iota // found and version understood
	StatusNotFound               // executable not on PATH
	StatusError                  // found, but it could not be run or the version output was unrecognized
)

// String makes Status printable. fmt calls this automatically
// whenever a Status is printed with %s or %v.
func (s Status) String() string {
	switch s {
	case StatusOK:
		return "OK"
	case StatusNotFound:
		return "not found"
	case StatusError:
		return "error"
	default:
		return fmt.Sprintf("Status(%d)", int(s))
	}
}

// Tool describes one developer tool to check.
type Tool struct {
	Name           string   // human-readable name, e.g. "Node.js"
	Command        string   // executable to look up on PATH, e.g. "node"
	VersionArgs    []string // arguments that make it print its version, e.g. {"--version"}
	VersionPattern string   // regex; first capture group must be the version string

	// Fallbacks are other invocations to try when the primary one is not on
	// PATH or does not report a version. They exist for tools whose
	// conventional name is not the reliable one on every platform: on Windows,
	// "python" may be the Microsoft Store placeholder while the real
	// interpreter is reached through the "py" launcher.
	Fallbacks []Invocation
}

// Invocation is one way to ask a tool for its version.
type Invocation struct {
	Command     string
	VersionArgs []string
}

// Result is what we learned about one tool.
type Result struct {
	Tool    Tool
	Status  Status
	Version string // e.g. "2.51.0"; only meaningful when Status == StatusOK
	Path    string // full path of the executable, if it was found
	Err     error  // underlying failure, only meaningful when Status == StatusError
}

// Check looks up one tool and, if present, asks it for its version.
// timeout bounds how long each child process may run.
//
// The primary command is tried first, then each fallback. A candidate counts as
// present when it resolves on PATH; if one is present but cannot report a
// version, the next candidate is tried, and "error" is only reported when none
// succeeded. That is what keeps a placeholder such as the Windows Store
// "python" stub from hiding a working interpreter behind it.
func Check(tool Tool, timeout time.Duration) Result {
	res := Result{Tool: tool}
	found := false
	var lastErr error

	for _, inv := range tool.invocations() {
		// Step 1: does the executable exist on PATH at all?
		path, err := exec.LookPath(inv.Command)
		if err != nil {
			continue
		}
		found = true
		res.Path = path

		// Step 2: run "<path> <versionArgs>" with a deadline.
		version, err := readVersion(path, inv.VersionArgs, tool.VersionPattern, timeout)
		if err != nil {
			lastErr = err
			continue
		}

		res.Version = version
		res.Status = StatusOK
		res.Err = nil
		return res
	}

	if !found {
		res.Status = StatusNotFound
		return res
	}
	res.Status = StatusError
	res.Err = lastErr
	return res
}

// invocations is the primary command followed by its fallbacks.
func (t Tool) invocations() []Invocation {
	out := make([]Invocation, 0, 1+len(t.Fallbacks))
	out = append(out, Invocation{Command: t.Command, VersionArgs: t.VersionArgs})
	out = append(out, t.Fallbacks...)
	return out
}

// readVersion runs one resolved executable and extracts the version from what
// it printed. Errors carry no output: a version line is tool noise, and the
// message only needs to say the shape did not match.
func readVersion(path string, args []string, pattern string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// We pass the resolved path, not the bare command name, so the
	// child runs exactly the program we found.
	cmd := exec.CommandContext(ctx, path, args...)

	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out // some tools print their version to stderr

	if err := cmd.Run(); err != nil {
		return "", err
	}

	version := extractVersion(pattern, out.String())
	if version == "" {
		return "", fmt.Errorf("version output did not match pattern %q", pattern)
	}
	return version, nil
}

// CheckAll checks every tool at once. Each check spends its time waiting on a
// child process, so running them together keeps a scan bounded by the slowest
// tool rather than by the sum of all of them. Results keep the input order.
func CheckAll(list []Tool, timeout time.Duration) []Result {
	results := make([]Result, len(list))
	var wg sync.WaitGroup
	wg.Add(len(list))
	for i, t := range list {
		go func(i int, t Tool) {
			defer wg.Done()
			results[i] = Check(t, timeout)
		}(i, t)
	}
	wg.Wait()
	return results
}

// extractVersion returns the first capture group of the first match of
// pattern in output, or "" if the output does not match.
func extractVersion(pattern, output string) string {
	// MustCompile panics on an invalid pattern. That is acceptable here:
	// patterns come from our own source code, never from user input.
	re := regexp.MustCompile(pattern)
	m := re.FindStringSubmatch(output)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}
