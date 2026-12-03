package project

import (
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Python support is deliberately name-only, for the same reason the Node.js
// side is. A rule needs to know *which* packages a project asks for — the
// database rule matches client library names — and nothing else. Version
// specifiers, extras, environment markers, URLs and hashes are read far enough
// to find the name and then dropped, so no dependency string can reach a report.

// pythonDependencyFiles are the manifests whose declared package names are
// read, in a fixed order. poetry.lock is absent on purpose: it is generated,
// and the pyproject that produced it already names the packages.
var pythonDependencyFiles = []string{"requirements.txt", "pyproject.toml", "Pipfile"}

// pythonDependencies returns every package name the project's Python manifests
// declare, normalized (lowercase, "." and "_" become "-") and sorted, so the
// result is stable and comparable with a table of client libraries.
func pythonDependencies(fsys fs.FS, root string, present map[string]bool) ([]string, error) {
	seen := make(map[string]bool)
	for _, name := range pythonDependencyFiles {
		if !present[name] {
			continue
		}
		data, err := fs.ReadFile(fsys, path.Join(root, name))
		if err != nil {
			return nil, err
		}
		var names []string
		switch name {
		case "requirements.txt":
			names = requirementNames(string(data))
		default:
			// pyproject.toml and Pipfile are both TOML, and both put their
			// dependencies in tables this scanner can read without a parser.
			names = tomlDependencyNames(string(data))
		}
		for _, n := range names {
			if n == "" || n == "python" {
				continue
			}
			seen[normalizePythonName(n)] = true
		}
	}

	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

// requirementNames reads package names from a pip requirements file.
//
// A line may be a comment, an option ("-r base.txt", "--index-url ..."), a
// local path, a VCS or archive URL, or a requirement like
//
//	psycopg2-binary[pool]>=2.9,<3 ; python_version >= "3.9"
//
// The name is the text before the first character that starts an extra,
// specifier, marker or direct reference. Anything with a path separator or a
// colon is not a package name and is skipped.
func requirementNames(content string) []string {
	var names []string
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		if name := requirementName(line); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// requirementName extracts the distribution name from one PEP 508 requirement
// string, such as "psycopg[binary]>=3 ; python_version > '3.9'". It returns ""
// when the text does not name a package (an option, a URL, a local path).
func requirementName(spec string) string {
	line := strings.TrimSpace(spec)
	if line == "" || strings.HasPrefix(line, "-") {
		return ""
	}
	if i := strings.IndexByte(line, '#'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	if line == "" {
		return ""
	}
	end := strings.IndexAny(line, " \t<>=!~;[(@")
	name := line
	if end >= 0 {
		name = line[:end]
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "/:\\") {
		return ""
	}
	return name
}

// requirementNamesFromStrings extracts a name from each PEP 508 string of a
// TOML array, dropping anything that does not name a package.
func requirementNamesFromStrings(specs []string) []string {
	var names []string
	for _, spec := range specs {
		if name := requirementName(spec); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// tomlDependencyNames reads package names from a TOML manifest: PEP 621
// `[project] dependencies` and the optional-dependency tables, PEP 735
// `[dependency-groups]`, and Poetry's dependency tables (which Pipfile also
// resembles with its `[packages]` and `[dev-packages]` sections).
//
// Only the dependency tables are consulted, and only names are kept. That
// matters: a project literally named "redis" appears as `name = "redis"` in
// `[project]`, and treating that as a dependency would be a false finding.
func tomlDependencyNames(content string) []string {
	var names []string
	section := ""
	inArray := false

	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(stripTomlComment(raw))
		if line == "" {
			continue
		}

		// Continuation lines of a multi-line array are all PEP 508 strings.
		if inArray {
			names = append(names, requirementNamesFromStrings(quotedStrings(line))...)
			if strings.Contains(line, "]") {
				inArray = false
			}
			continue
		}

		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(strings.Trim(line, "[]"))
			continue
		}

		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.Trim(strings.TrimSpace(line[:eq]), `"'`)
		value := strings.TrimSpace(line[eq+1:])

		switch {
		case section == "project":
			// Exactly one key holds the dependencies; name, version and
			// requires-python are not packages.
			if key != "dependencies" {
				continue
			}
			names = append(names, requirementNamesFromStrings(quotedStrings(value))...)
			if strings.HasPrefix(value, "[") && !strings.Contains(value, "]") {
				inArray = true
			}
		case section == "project.optional-dependencies" || section == "dependency-groups":
			names = append(names, requirementNamesFromStrings(quotedStrings(value))...)
			if strings.HasPrefix(value, "[") && !strings.Contains(value, "]") {
				inArray = true
			}
		case isPoetryDependencySection(section) || section == "packages" || section == "dev-packages":
			// Table form: the key is the package name, the value its
			// specifier or inline table. Poetry allows nothing but names
			// here, so a keyed entry is a dependency — except "python",
			// which is a language constraint, not a package.
			if key != "" && key != "python" {
				names = append(names, key)
			}
		}
	}
	return names
}

// isPoetryDependencySection reports whether a TOML section holds Poetry
// dependencies, including the grouped form
// `[tool.poetry.group.<name>.dependencies]`.
func isPoetryDependencySection(section string) bool {
	if section == "tool.poetry.dependencies" || section == "tool.poetry.dev-dependencies" {
		return true
	}
	return strings.HasPrefix(section, "tool.poetry.group.") && strings.HasSuffix(section, ".dependencies")
}

// stripTomlComment removes a trailing "#" comment while leaving a "#" inside a
// quoted string alone.
func stripTomlComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '#':
			return line[:i]
		}
	}
	return line
}

// quotedStrings returns the contents of every single- or double-quoted string
// in a line, in order.
func quotedStrings(line string) []string {
	var out []string
	for {
		start := strings.IndexAny(line, `"'`)
		if start < 0 {
			return out
		}
		quote := line[start]
		rest := line[start+1:]
		end := strings.IndexByte(rest, quote)
		if end < 0 {
			return out
		}
		out = append(out, rest[:end])
		line = rest[end+1:]
	}
}

// normalizePythonName applies the PEP 503 equivalence rule that matters here:
// case is insignificant and dots, underscores and hyphens are interchangeable.
// Client-library names in the rules table are written in this form, so a
// project may declare "psycopg2_binary" or "Psycopg2-Binary" and still match.
func normalizePythonName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "_", "-")
	name = strings.ReplaceAll(name, ".", "-")
	return name
}
