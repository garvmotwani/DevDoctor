package diagnostics

import (
	"fmt"

	"github.com/garvmotwani/DevDoctor/internal/process"
	"github.com/garvmotwani/DevDoctor/internal/project"
)

// CrossRule is a diagnostic that needs both halves of a scan: what the project
// declares and what the machine is actually running. Keeping it a separate type
// means project rules stay pure functions of a Report, and port rules stay pure
// functions of a Snapshot, while this one class of check reads both.
type CrossRule func(project.Report, process.Snapshot) []Diagnostic

// CrossRules returns the rules that compare project evidence with machine
// evidence, in display order.
func CrossRules() []CrossRule {
	return []CrossRule{
		declaredDatabaseNotListening,
	}
}

// RunCross applies each cross rule in order and concatenates the results,
// mirroring Run and RunPorts.
func RunCross(rep project.Report, s process.Snapshot, rules []CrossRule) []Diagnostic {
	var out []Diagnostic
	for _, rule := range rules {
		out = append(out, rule(rep, s)...)
	}
	return out
}

// databaseClient is one library family and the port it connects to by default.
// The package names are the exact names a manifest declares, never guesses at
// prefixes: "pg" is a PostgreSQL client, "pg-format" is not.
type databaseClient struct {
	Label    string
	Port     int
	Packages []string
}

var databaseClients = []databaseClient{
	{Label: "PostgreSQL", Port: 5432, Packages: []string{
		"pg", "pg-promise", "postgres", "psycopg", "psycopg2", "psycopg2-binary", "asyncpg",
	}},
	{Label: "MySQL", Port: 3306, Packages: []string{
		"mysql", "mysql2", "mysqlclient", "pymysql", "mysql-connector-python",
	}},
	{Label: "Redis", Port: 6379, Packages: []string{
		"redis", "ioredis",
	}},
	{Label: "MongoDB", Port: 27017, Packages: []string{
		"mongodb", "mongoose", "pymongo",
	}},
}

// declaredDatabaseNotListening implements DB-001: package.json names a database
// client, but nothing is listening on that database's default port.
//
// Information only. A remote database, a container, a non-default port or a
// service that starts on demand are all ordinary setups, so a warning here
// would be crying wolf about a machine that is working exactly as intended.
//
// The rule stays silent when the port inspection itself was limited: absence of
// a listener is only evidence if the inspection could see listeners at all.
func declaredDatabaseNotListening(rep project.Report, s process.Snapshot) []Diagnostic {
	if s.Note != "" {
		return nil
	}

	// A Node.js manifest and the Python manifests are the two places this scan
	// learns a client library's name. Keeping them labelled means the evidence
	// says which file to look at, instead of blaming package.json for a Python
	// dependency.
	type declaration struct {
		source string
		deps   []string
	}
	var declared []declaration
	if rep.Package != nil && len(rep.Package.Dependencies) > 0 {
		declared = append(declared, declaration{source: "package.json", deps: rep.Package.Dependencies})
	}
	if len(rep.PythonDependencies) > 0 {
		declared = append(declared, declaration{source: "the Python dependency files", deps: rep.PythonDependencies})
	}
	if len(declared) == 0 {
		return nil
	}

	listening := make(map[int]bool, len(s.Ports))
	for _, l := range s.Ports {
		listening[l.Port] = true
	}

	var out []Diagnostic
	for _, db := range databaseClients {
		if listening[db.Port] {
			continue
		}
		// One finding per database, even when both a Node.js and a Python
		// client are declared: they point at the same idle port.
		for _, group := range declared {
			name, ok := matchingDependency(group.deps, db.Packages)
			if !ok {
				continue
			}
			out = append(out, Diagnostic{
				ID: "DB-001",
				Explanation: "The rule matches declared dependency names against a fixed table of database clients and their default ports, then looks for that port among the listeners. " +
					"Dependency names come from package.json or from the Python manifests (requirements.txt, pyproject.toml, Pipfile), which are read for names only. " +
					"A remote database, a container or a non-default port looks the same as an idle one, which is why this is information, and it stays silent when the port inspection itself was limited.",
				Severity: SeverityInfo,
				Title:    fmt.Sprintf("Project declares %s; port %d is not in use", db.Label, db.Port),
				Description: fmt.Sprintf("%s is declared in %s, and that client usually connects to %s on port %d, "+
					"but nothing is listening there. The database may be remote, running in a container, or on "+
					"another port, so this is reported as information rather than a fault.", name, group.source, db.Label, db.Port),
				Evidence: fmt.Sprintf("%s is declared in %s; no listener was found on port %d.", name, group.source, db.Port),
				// No SuggestedFix: starting a database is not a safe guess.
			})
			break
		}
	}
	return out
}

// matchingDependency returns the first declared name that matches one of the
// client package names. Dependencies are sorted by the scanner, so the answer
// is deterministic when a project declares two clients for the same database.
func matchingDependency(deps, packages []string) (string, bool) {
	for _, dep := range deps {
		for _, pkg := range packages {
			if dep == pkg {
				return dep, true
			}
		}
	}
	return "", false
}
