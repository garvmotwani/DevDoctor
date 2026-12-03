package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// options is the parsed command line.
type options struct {
	format  string // output form: "" (text), "json" or "github"
	explain bool   // include each rule's explanation in the text report
	help    bool   // print usage and stop
	version bool   // print the version and stop
	serve   bool   // host the local browser dashboard
	failOn  string // lowest severity that exits 1; "" means the default
	dir     string // directory to scan; "" means the current directory
}

// Output formats accepted by --format.
const (
	formatText   = "text"
	formatJSON   = "json"
	formatGitHub = "github"
)

// Failure levels accepted by --fail-on, from the most to the least strict.
const (
	failOnInfo    = "info"
	failOnWarning = "warning" // the default, matching earlier behaviour
	failOnError   = "error"
	failOnNone    = "none"
)

// usageText is shown for --help and appended to every usage error.
const usageText = `DevDoctor — local-first developer diagnostics

Usage:
  devdoctor [flags]                      scan the current directory
  devdoctor scan [flags] [directory]     scan a directory
  devdoctor serve [directory]            host a local browser dashboard

Flags:
  --format <text|json|github>  output form (default: text)
  --json                       shorthand for --format json
  --fail-on <level>            lowest severity that exits 1
                               info, warning (default), error or none
  --explain                    add how each rule decided, and what it
                               deliberately did not inspect
  --version                    print the version and stop
  --help                       show this message

Output:
  text    the report a person reads
  json    one JSON document on stdout
  github  GitHub Actions annotations, for a pull request's checks view.
          Each finding becomes ::warning or ::error with its rule ID in the
          title, and the summary becomes a ::notice. Nothing is uploaded.

Dashboard:
  The serve command listens only on the first available address from
  http://127.0.0.1:8080 through :8089 and never uploads project data.
  Press Ctrl+C to stop it.

Exit codes:
  0  scan completed, nothing at or above --fail-on was found
  1  scan completed, something at or above --fail-on was found
  2  invalid usage, invalid path, or scan failure

  --fail-on info     informational notes also exit 1
  --fail-on warning  the default: warnings and errors exit 1
  --fail-on error    only errors exit 1
  --fail-on none     never exit 1; use the report, not the exit code

`

// setFormat records the requested output format. --json is shorthand for
// --format json; asking for two different formats at once is an error rather
// than a guess about which one was meant.
func (o *options) setFormat(format string) error {
	switch format {
	case formatText, formatJSON, formatGitHub:
	default:
		return fmt.Errorf("unknown output format %q (want text, json or github)", format)
	}
	if o.format != "" && o.format != format {
		return fmt.Errorf("conflicting output formats %q and %q", o.format, format)
	}
	o.format = format
	return nil
}

// setFailOn records the --fail-on level: the lowest severity that still
// makes the scan exit 1. "none" keeps the report but always exits 0, which
// is what a workflow that only wants annotations asks for.
func (o *options) setFailOn(level string) error {
	switch level {
	case failOnInfo, failOnWarning, failOnError, failOnNone:
		o.failOn = level
		return nil
	}
	return fmt.Errorf("unknown --fail-on level %q (want info, warning, error or none)", level)
}

// parseArgs turns raw arguments into options.
//
// Parsing is deliberately strict: anything that is not a flag or a
// subcommand we understand is an error. DevDoctor reports on whatever
// the user pointed it at, so guessing what a typo meant would be worse
// than refusing to run.
func parseArgs(args []string) (options, error) {
	var opts options
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json" || arg == "-json":
			if err := opts.setFormat(formatJSON); err != nil {
				return options{}, err
			}
		case arg == "--explain" || arg == "-explain":
			opts.explain = true
		case arg == "--help" || arg == "-h" || arg == "help":
			opts.help = true
		case arg == "--version" || arg == "-version":
			opts.version = true
		case arg == "--format" || arg == "--fail-on":
			// A flag that takes a value accepts both `--format json` and
			// `--format=json`; a missing value is a usage error rather
			// than a directory name to scan.
			if i+1 >= len(args) {
				return options{}, fmt.Errorf("%s needs a value", arg)
			}
			i++
			if arg == "--format" {
				if err := opts.setFormat(args[i]); err != nil {
					return options{}, err
				}
			} else if err := opts.setFailOn(args[i]); err != nil {
				return options{}, err
			}
		case strings.HasPrefix(arg, "--format="):
			if err := opts.setFormat(strings.TrimPrefix(arg, "--format=")); err != nil {
				return options{}, err
			}
		case strings.HasPrefix(arg, "--fail-on="):
			if err := opts.setFailOn(strings.TrimPrefix(arg, "--fail-on=")); err != nil {
				return options{}, err
			}
		case strings.HasPrefix(arg, "-"):
			// An unrecognized flag is never a directory name.
			return options{}, fmt.Errorf("unknown flag %q", arg)
		default:
			positional = append(positional, arg)
		}
	}

	if opts.help {
		return opts, nil
	}

	// No arguments at all keeps the original behaviour: scan here.
	if len(positional) == 0 {
		return opts, nil
	}
	if positional[0] != "scan" && positional[0] != "serve" {
		return options{}, fmt.Errorf("unknown command %q", positional[0])
	}
	if positional[0] == "serve" {
		if opts.format != "" {
			return options{}, errors.New("--json and --format cannot be used with the serve command")
		}
		if opts.explain {
			// The dashboard already reveals the same text per diagnostic,
			// so accepting the flag here would silently do nothing.
			return options{}, errors.New("--explain cannot be used with the serve command")
		}
		if opts.failOn != "" {
			// The dashboard has no exit code, so the level would do nothing.
			return options{}, errors.New("--fail-on cannot be used with the serve command")
		}
		opts.serve = true
	}

	switch len(positional) - 1 {
	case 0:
		return opts, nil
	case 1:
		opts.dir = positional[1]
		return opts, nil
	default:
		return options{}, fmt.Errorf("too many arguments for %q (expected at most one directory)", positional[0])
	}
}

// resolveRoot turns the requested directory into an absolute path and
// proves it is a directory before anything scans it. An empty dir
// means "wherever the user is", which is the default behaviour.
func resolveRoot(dir string) (string, error) {
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("could not determine working directory: %w", err)
		}
		return wd, nil
	}

	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("invalid path \"%s\": %w", dir, err)
	}
	info, err := os.Stat(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("invalid path \"%s\": does not exist", dir)
	}
	if err != nil {
		return "", fmt.Errorf("invalid path \"%s\": %w", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("invalid path \"%s\": not a directory", dir)
	}
	return abs, nil
}
