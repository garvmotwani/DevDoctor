package diagnostics

import (
	"fmt"
	"strings"

	"github.com/garvmotwani/DevDoctor/internal/project"
)

// DefaultRules returns the current rule set, in display order.
// Adding a rule later means appending here — the engine does not care.
func DefaultRules() []Rule {
	return []Rule{
		invalidPackageManifest,
		conflictingLockfiles,
		declaredManagerConflict,
		unsupportedNodeRange,
		nodeVersionMismatch,
		goToolchainOlderThanModule,
		goSourcesWithoutModule,
		goModuleWithoutSum,
		missingRunnableScripts,
		buildWithoutTest,
		missingNodeModules,
		missingPythonEnvironment,
		missingGitRepository,
		installedDirsNotIgnored,
		missingDockerIgnore,
		dockerIgnoreMissesEnv,
		envFileNotIgnored,
		missingEnvFile,
		missingEnvKeys,
		emptyEnvVariables,
		malformedEnvLines,
		undocumentedEnvKeys,
		envExampleHasValues,
		keyMaterialAtRoot,
		localEnvFilesNotIgnored,
		missingDependencyAudit,
	}
}

// envExampleName is the example env file the scan read. A report built without
// one falls back to the conventional name, so a message always names a file.
func envExampleName(rep project.Report) string {
	if rep.EnvExampleFile != "" {
		return rep.EnvExampleFile
	}
	return ".env.example"
}

// invalidPackageManifest reports malformed JSON without echoing parser detail
// or file contents. package.json is executable project configuration, so a
// syntax error can stop package tools before the application ever starts.
func invalidPackageManifest(rep project.Report) []Diagnostic {
	if !rep.PackageErr {
		return nil
	}
	return []Diagnostic{{
		ID: "PKG-001",
		Explanation: "This rule only tries to decode package.json as JSON; it does not read the scripts, dependencies or any other field. " +
			"A parse error is therefore reported without the file's content, and a manifest that parses is never judged on what it says.",
		Severity:     SeverityError,
		Title:        "package.json is not valid JSON",
		Description:  "DevDoctor could not parse package.json. Node package managers and project tooling require valid JSON, so installs and scripts may fail until the syntax is corrected.",
		Evidence:     "package.json exists but could not be parsed as JSON.",
		SuggestedFix: "Fix the JSON syntax in package.json",
	}}
}

// conflictingLockfiles reports multiple package-manager lockfiles. Choosing
// one install command in this situation risks modifying the wrong dependency
// graph, so the existing dependency rule deliberately offers no command.
func conflictingLockfiles(rep project.Report) []Diagnostic {
	managers := rep.PackageManagers()
	if len(managers) < 2 {
		return nil
	}
	return []Diagnostic{{
		ID: "DEP-002",
		Explanation: "DevDoctor counts lockfiles by name only: it does not read them or compare their contents. " +
			"Two different lockfile names are the whole evidence, which is why the rule cannot say which manager is the right one.",
		Severity:     SeverityWarning,
		Title:        "Multiple package-manager lockfiles detected",
		Description:  "This project has lockfiles for more than one package manager. Those files can resolve different dependency trees, making installs and builds inconsistent across machines.",
		Evidence:     fmt.Sprintf("Lockfiles indicate: %s.", strings.Join(managers, ", ")),
		SuggestedFix: "Choose one package manager and remove the obsolete lockfiles",
	}}
}

// declaredManagerConflict implements DEP-003: package.json names one package
// manager while the project's only lockfile belongs to another. The two produce
// different dependency trees, so an install that honours the declaration and a
// CI job that installs from the lockfile disagree about what is installed.
//
// Only the manager name is compared, never its version or integrity hash, and
// the rule stays quiet whenever the evidence is ambiguous: a fresh project with
// no lockfile says nothing, and several lockfiles are DEP-002's finding.
func declaredManagerConflict(rep project.Report) []Diagnostic {
	declared, ok := rep.DeclaredPackageManager()
	if !ok {
		return nil
	}
	managers := rep.PackageManagers()
	if len(managers) != 1 || managers[0] == declared {
		return nil
	}
	return []Diagnostic{{
		ID: "DEP-003",
		Explanation: "The rule reads the manager name in package.json's packageManager field, ignoring the version and integrity hash beside it, " +
			"and compares it with the manager that a single lockfile implies. " +
			"It stays silent with no lockfile, with more than one lockfile (DEP-002 reports that), and when the field names a manager it does not recognize, so a warning always rests on one declared name and one lockfile name.",
		Severity: SeverityWarning,
		Title:    "Declared package manager does not match the lockfile",
		Description: fmt.Sprintf("package.json declares %s as the package manager, but the project's only lockfile belongs to %s. "+
			"An install run with the declared manager rewrites the dependency tree without updating that lockfile, and an install that "+
			"follows the lockfile produces a different tree, so a developer and CI can end up with different dependencies. "+
			"DevDoctor does not choose between them: which manager the project uses is the author's decision.", declared, managers[0]),
		Evidence: fmt.Sprintf("package.json declares packageManager %q; lockfiles indicate %s.", rep.Package.PackageManager, managers[0]),
		// No SuggestedFix: removing a lockfile or a declaration is a
		// decision about the project, not a command to run.
	}}
}

// missingNodeModules implements Rule 1: package.json exists but
// node_modules does not.
func missingNodeModules(rep project.Report) []Diagnostic {
	if !rep.Present["package.json"] || rep.Present["node_modules"] {
		return nil
	}
	fix := ""
	if manager, ok := rep.PackageManager(); ok {
		fix = manager + " install"
	}
	description := "Your project declares Node.js dependencies in package.json, but node_modules was not found. The application will not start until dependencies are installed."
	if fix == "" {
		description += " DevDoctor could not identify one package manager safely, so it is not suggesting an install command."
	}
	return []Diagnostic{{
		ID: "DEP-001",
		Explanation: "The rule compares two things the scan saw: package.json exists, and node_modules does not. " +
			"It never installs anything, and it does not check whether the manifest declares dependencies at all.",
		Severity:     SeverityWarning,
		Title:        "Node dependencies may not be installed",
		Description:  description,
		Evidence:     "package.json exists; node_modules does not exist.",
		SuggestedFix: fix,
	}}
}

// missingPythonEnvironment implements Rule 2: a Python dependency
// file is present but no virtual environment directory was detected.
// Severity is info on purpose — a project without a local venv is not
// necessarily broken (system-wide installs are legitimate), so this
// reports what we saw instead of declaring a fault.
func missingPythonEnvironment(rep project.Report) []Diagnostic {
	files := presentOf(rep, "requirements.txt", "pyproject.toml", "setup.py")
	if len(files) == 0 || rep.Present[".venv"] || rep.Present["venv"] {
		return nil
	}
	return []Diagnostic{{
		ID: "PY-001",
		Explanation: "The rule looks for the directory names .venv and venv at the project root. " +
			"A virtual environment kept elsewhere, or one managed by conda or a container, is invisible to that check.",
		Severity:    SeverityInfo,
		Title:       "Python environment not detected",
		Description: "A Python dependency file was found, but no virtual environment directory (.venv or venv) is present. This may be intentional if dependencies are installed system-wide.",
		Evidence:    fmt.Sprintf("%s present; .venv and venv do not exist.", strings.Join(files, ", ")),
		// No SuggestedFix: we deliberately do not assume a venv is
		// required, so recommending one would be over-eager.
	}}
}

// missingGitRepository implements Rule 3: project files but no .git.
// Informational, not an error: many directories legitimately are not
// repositories (scratch dirs, extracted archives).
func missingGitRepository(rep project.Report) []Diagnostic {
	if rep.Present[".git"] {
		return nil
	}
	// Only strong indicators count. A lone .env or .gitignore is not
	// enough to claim "this is a project that should be tracked".
	files := presentOf(rep, sourceIndicators...)
	if len(files) == 0 {
		return nil
	}
	return []Diagnostic{{
		ID: "GIT-001",
		Explanation: "Only project markers count: a manifest, a lockfile or a Docker file. " +
			"Configuration and installed-dependency entries are ignored as evidence, because scratch directories contain a .env, a .gitignore or a stray node_modules too. " +
			"The repository root is looked for in every parent directory as well, so a subdirectory of a checkout never reaches this rule.",
		Severity:     SeverityInfo,
		Title:        "No Git repository detected",
		Description:  "This directory contains project files, but no .git directory was found in it or in any parent directory, so changes here are not under version control.",
		Evidence:     fmt.Sprintf("%s found; no .git entry exists here or above.", strings.Join(files, ", ")),
		SuggestedFix: "git init",
	}}
}

// envFileNotIgnored implements ENV-005: a local .env sits in a Git working
// tree that does not ignore it. This is the one environment finding with a
// consequence outside the machine: an ordinary `git add -A` can publish local
// secrets, and a commit already made keeps them in the repository's history.
//
// The rule reads no values and runs no Git commands, so it states only what
// the ignore files say. It stays silent when an ignore file could not be read,
// because "not ignored" would then be a claim without evidence.
func envFileNotIgnored(rep project.Report) []Diagnostic {
	if !rep.Present[".env"] || !rep.Present[".git"] || rep.IgnoreIncomplete {
		return nil
	}
	if rep.Ignores(".env") {
		return nil
	}
	evidence := ".env exists in a Git working tree; .gitignore does not exist."
	if rep.Present[".gitignore"] {
		evidence = ".env exists in a Git working tree; .gitignore does not list .env."
	}
	return []Diagnostic{{
		ID: "ENV-005",
		Explanation: "The rule reads only the pattern lines of .git/info/exclude and .gitignore and asks whether any of them matches the name .env. " +
			"It never reads the .env file or runs Git, so it reports what the ignore files declare, not what the repository index actually tracks. " +
			"It stays silent when an ignore file cannot be read, because 'not ignored' would then be a claim it cannot support.",
		Severity: SeverityWarning,
		Title:    "Local .env is not ignored by Git",
		Description: "This directory is a Git repository and contains a .env file, but Git is not told to ignore it. " +
			"A commit that adds every file can publish local secrets, and anything already committed stays in the " +
			"repository's history even after the file is ignored.",
		Evidence: evidence,
		// No SuggestedFix: changing .gitignore is a file edit, and
		// DevDoctor never edits project files.
	}}
}

// missingEnvFile implements ENV-001: an example file exists but the
// real .env does not. The example is a template; the app usually
// needs a filled-in copy.
func missingEnvFile(rep project.Report) []Diagnostic {
	if rep.Present[".env"] || rep.EnvExample == nil {
		return nil
	}
	name := envExampleName(rep)
	return []Diagnostic{{
		ID: "ENV-001",
		Explanation: "The rule compares two file names, .env and the project's example env file, and reads neither. " +
			"It therefore cannot say which variables the application needs; ENV-002 does that, and only when both files exist.",
		Severity:    SeverityWarning,
		Title:       "No .env file found",
		Description: fmt.Sprintf("This project includes a %s file but no .env file. The example is a template: applications typically expect a real .env with local values, and may fail at startup without one.", name),
		Evidence:    fmt.Sprintf("%s exists; .env does not exist.", name),
		// No SuggestedFix: copying a file is spelled differently per
		// platform and shell, and DevDoctor never does it for the user.
	}}
}

// missingEnvKeys implements ENV-002: names declared in .env.example
// with no counterpart in .env. Only names are reported — a variable
// name is configuration, its value is a secret.
func missingEnvKeys(rep project.Report) []Diagnostic {
	if rep.Env == nil || rep.EnvExample == nil {
		return nil
	}
	var missing []string
	for _, name := range rep.EnvExample.Keys {
		if !rep.Env.Has(name) {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	name := envExampleName(rep)
	return []Diagnostic{{
		ID: "ENV-002",
		Explanation: "Both files are parsed for variable names only, and the values are discarded. " +
			"A name counts as missing only when the example env file declares it and .env does not, so a value supplied by the shell or the host platform still counts as missing here.",
		Severity:    SeverityWarning,
		Title:       "Environment variables missing from .env",
		Description: fmt.Sprintf("These variables are declared in %s but are not set in .env. If the application reads them at startup, it may fail or behave unexpectedly.", name),
		Evidence:    fmt.Sprintf("Declared in %s, absent from .env: %s", name, strings.Join(missing, ", ")),
	}}
}

// emptyEnvVariables implements ENV-003: KEY= with nothing after it.
// Most loaders treat an empty value as unset, which is rarely what the
// author intended.
func emptyEnvVariables(rep project.Report) []Diagnostic {
	if rep.Env == nil || len(rep.Env.Empty) == 0 {
		return nil
	}
	return []Diagnostic{{
		ID: "ENV-003",
		Explanation: "The parser marks a name empty when nothing follows the equals sign, including FOO=\"\" and whitespace-only values. " +
			"Emptiness is inspected and the text is dropped, so the report never carries what was there.",
		Severity:    SeverityWarning,
		Title:       "Environment variables have no value",
		Description: "These variables are declared in .env but assigned nothing, which most loaders treat as unset. If the application requires them, startup will likely fail.",
		Evidence:    fmt.Sprintf("Declared with an empty value: %s", strings.Join(rep.Env.Empty, ", ")),
	}}
}

// malformedEnvLines implements ENV-004: a line that is not
// NAME=value. Only line numbers are reported. Echoing the line itself
// would risk printing a secret, since a malformed line is often a
// pasted value or a password with a typo.
func malformedEnvLines(rep project.Report) []Diagnostic {
	if rep.Env == nil || len(rep.Env.Malformed) == 0 {
		return nil
	}
	lines := make([]string, len(rep.Env.Malformed))
	for i, n := range rep.Env.Malformed {
		lines[i] = fmt.Sprintf("line %d", n)
	}
	return []Diagnostic{{
		ID: "ENV-004",
		Explanation: "A line is recorded only when it is not a valid NAME=value pair, and only its line number is kept: a malformed line is often a pasted value, so its text is never stored. " +
			"Comments and blank lines are skipped by the parser and cannot be reported.",
		Severity:    SeverityWarning,
		Title:       "Malformed lines in .env",
		Description: "These lines are not NAME=value pairs, so most loaders ignore them and the variables they were meant to set stay unset. Line contents are not shown because a malformed line may contain a secret.",
		Evidence:    fmt.Sprintf("Could not parse: %s", strings.Join(lines, ", ")),
	}}
}

// undocumentedEnvKeys implements ENV-006, the reverse of ENV-002: a variable is
// set in .env but .env.example never mentions it.
//
// Information, not a warning. ENV-002 describes a missing setting as a likely
// startup failure, which is a claim the two files support. A name that exists
// only locally may be a required setting somebody forgot to document, or a
// machine-specific override that has no business in the example — nothing in
// the files distinguishes the two, so the rule reports the fact and leaves the
// judgement to the author.
func undocumentedEnvKeys(rep project.Report) []Diagnostic {
	if rep.Env == nil || rep.EnvExample == nil {
		return nil
	}
	var undocumented []string
	for _, name := range rep.Env.Keys {
		if !rep.EnvExample.Has(name) {
			undocumented = append(undocumented, name)
		}
	}
	if len(undocumented) == 0 {
		return nil
	}
	name := envExampleName(rep)
	return []Diagnostic{{
		ID: "ENV-006",
		Explanation: "Both files are parsed for variable names only, and the values are discarded. " +
			"A name counts as undocumented when .env declares it and the example env file does not; the rule cannot tell a required setting from a machine-local override, which is why it is information rather than a warning.",
		Severity: SeverityInfo,
		Title:    fmt.Sprintf("Environment variables are undocumented in %s", name),
		Description: fmt.Sprintf("These variables are set in .env but are not listed in %s, so someone cloning the project has no way to know "+
			"they exist and their setup may fail or behave differently. A value that is genuinely machine-local belongs in .env.local "+
			"instead, but DevDoctor cannot tell the two cases apart from names alone.", name),
		Evidence: fmt.Sprintf("Declared in .env, absent from %s: %s", name, strings.Join(undocumented, ", ")),
		// No SuggestedFix: documenting a variable means editing a file, and
		// whether it should be documented at all is the author's call.
	}}
}

// credentialName reports whether a variable name describes a credential
// rather than ordinary configuration. The test is on the name only, which is
// why SEC-001 states what it observed instead of claiming a value is secret.
func credentialName(name string) bool {
	upper := strings.ToUpper(name)
	for _, marker := range []string{
		"SECRET", "TOKEN", "PASSWORD", "PASSWD", "APIKEY", "API_KEY",
		"PRIVATE", "CREDENTIAL", "SIGNING",
	} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return upper == "KEY" || strings.HasSuffix(upper, "_KEY")
}

// envExampleHasValues implements SEC-001: the example environment file is
// meant to be committed, but it carries values for credential-shaped names.
//
// Values themselves are never kept, so the rule cannot say a value is secret;
// it says what is provable — a non-placeholder value exists in a file designed
// to be shared. Severity is a warning because an example file is normally the
// one env file that reaches a repository, and a real value there is already
// public to everyone with access.
func envExampleHasValues(rep project.Report) []Diagnostic {
	if rep.EnvExample == nil {
		return nil
	}
	var names []string
	for _, name := range rep.EnvExample.Populated {
		if credentialName(name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	name := envExampleName(rep)
	return []Diagnostic{{
		ID: "SEC-001",
		Explanation: "The rule keeps the variable names from the project's example env file and checks whether the value beside a credential-shaped name is anything other than a placeholder: angle brackets, words like changeme or example, or repeated filler such as ****. " +
			"Values are inspected for that shape and thrown away, so it cannot tell a real key from a convincing fake — only that a file meant to be published carries a value.",
		Severity: SeverityWarning,
		Title:    fmt.Sprintf("%s holds credential-shaped values", name),
		Description: "An example environment file is written to be committed and shared, so any value in it is readable by everyone with access to the repository. " +
			"These variables are named like credentials and hold something other than an obvious placeholder. " +
			"If any value is real, replace it with a placeholder such as <your-key> and treat the value as exposed: " +
			"Git keeps it in the history even after the file changes, so rotate it at the provider.",
		Evidence: fmt.Sprintf("%s holds a value for: %s.", name, strings.Join(names, ", ")),
		// No SuggestedFix: replacing values is a file edit, and rotation
		// happens at the provider. DevDoctor only describes both.
	}}
}

// keyMaterialAtRoot implements SEC-002: a key-shaped file sits at the project
// root in a Git working tree that does not ignore it. Only names are known, so
// the rule reports the exposure it can prove and leaves the "is it really a
// private key?" judgement to the person who can open the file.
func keyMaterialAtRoot(rep project.Report) []Diagnostic {
	if len(rep.KeyFiles) == 0 || !rep.Present[".git"] || rep.IgnoreIncomplete {
		return nil
	}
	var exposed []string
	for _, name := range rep.KeyFiles {
		if !rep.Ignores(name) {
			exposed = append(exposed, name)
		}
	}
	if len(exposed) == 0 {
		return nil
	}
	return []Diagnostic{{
		ID: "SEC-002",
		Explanation: "Only file names at the project root are examined: a key or certificate-store extension, or one of the conventional SSH private key names. " +
			"Names suggesting public material (certificates, .pub files, CA chains) are excluded and no contents are opened, so the finding is about what Git would publish, not about what the file holds.",
		Severity: SeverityWarning,
		Title:    "Key-shaped file is not ignored by Git",
		Description: "These files sit at the project root and are named like private keys or certificate stores, and the project's Git ignore files do not cover them, " +
			"so an ordinary commit can publish them. DevDoctor read the file names only, never their contents. " +
			"If a file holds a private key, move it out of the repository, add it to .gitignore and rotate the key: " +
			"a commit would keep it in the history even after the file is ignored.",
		Evidence: fmt.Sprintf("Key-shaped names at the project root, not ignored by Git: %s.", strings.Join(exposed, ", ")),
		// No SuggestedFix: relocating a key is a file move, and DevDoctor
		// never edits or moves project files.
	}}
}

// localEnvFiles are the env files that hold real local values. .env.example is
// deliberately absent: it is the file meant to be shared.
var localEnvFiles = []string{".env.local", ".env.development", ".env.production", ".env.staging"}

// localEnvFilesNotIgnored implements SEC-003: ENV-005 widened to the sibling
// files frameworks load. The same evidence rules apply — silence when an
// ignore file could not be read, because "not ignored" would then be a claim
// without evidence.
func localEnvFilesNotIgnored(rep project.Report) []Diagnostic {
	if !rep.Present[".git"] || rep.IgnoreIncomplete {
		return nil
	}
	var exposed []string
	for _, name := range localEnvFiles {
		if rep.Present[name] && !rep.Ignores(name) {
			exposed = append(exposed, name)
		}
	}
	if len(exposed) == 0 {
		return nil
	}
	return []Diagnostic{{
		ID: "SEC-003",
		Explanation: "This is the same ignore-file check as ENV-005, applied to the sibling env files frameworks load. " +
			"Whether a given framework actually reads each file is not checked; the rule reports only that the file exists and the ignore patterns do not cover it.",
		Severity: SeverityWarning,
		Title:    "Local environment files are not ignored by Git",
		Description: "These environment files hold real local values, unlike .env.example, and this Git working tree is not told to ignore them. " +
			"A commit that adds every file can publish the secrets in them, and anything already committed stays in the repository's history. " +
			"Add them to .gitignore and rotate any value that was committed.",
		Evidence: fmt.Sprintf("Present but not ignored: %s.", strings.Join(exposed, ", ")),
		// No SuggestedFix: editing .gitignore is a file edit.
	}}
}

// auditTools are declared dependencies that already run a vulnerability audit,
// so SEC-004 stays quiet when one is present.
var auditTools = []string{"audit-ci", "better-npm-audit", "npm-audit-resolver", "osv-scanner", "snyk"}

// missingDependencyAudit implements SEC-004: a Node.js project declares
// dependencies but nothing that checks them against published advisories.
//
// Information only, and not a fault: dependency audits usually live in CI, and
// the audit itself needs an advisory database, which this offline tool cannot
// consult. The rule names the gap instead of pretending to scan for CVEs.
func missingDependencyAudit(rep project.Report) []Diagnostic {
	if rep.Package == nil {
		return nil
	}
	if rep.Package.HasScript("audit") {
		return nil
	}
	for _, dep := range rep.Package.Dependencies {
		for _, tool := range auditTools {
			if dep == tool {
				return nil
			}
		}
	}
	fix := ""
	if manager, ok := rep.PackageManager(); ok {
		fix = manager + " audit"
	}
	description := "This Node.js project declares dependencies but no audit script, so nothing in the project checks them against published vulnerability reports. " +
		"A dependency audit needs an advisory database, which DevDoctor cannot reach offline, so this is the one security check it reports as a gap rather than performing."
	if fix == "" {
		description += " DevDoctor could not identify one package manager safely, so it is not suggesting a command."
	}
	return []Diagnostic{{
		ID: "SEC-004",
		Explanation: "The rule looks for an audit script name or a declared audit tool, using the script and dependency names the scanner kept. " +
			"It does not read script bodies, run a package manager, or contact an advisory database, so a project that audits in CI without declaring it is still reported — as information, not a warning.",
		Severity:     SeverityInfo,
		Title:        "No dependency vulnerability check declared",
		Description:  description,
		Evidence:     "package.json exists; no \"audit\" script and no known audit tool is declared.",
		SuggestedFix: fix,
	}}
}

// sourceIndicators are the files whose presence means "this looks like
// a project worth tracking in Git". Deliberately conservative: configuration
// and installed-dependency entries must not trigger the rule. The list comes
// from the project package's marker table, so a new project type is evidence
// here without being added in a second place.
var sourceIndicators = project.EvidencePaths()

// presentOf returns the subset of paths that exist, in the order given.
// Reading a missing key (or a nil map) is legal in Go and yields the
// zero value, so a zero Report simply means "nothing present" — no nil
// check needed at call sites.
func presentOf(rep project.Report, paths ...string) []string {
	var out []string
	for _, p := range paths {
		if rep.Present[p] {
			out = append(out, p)
		}
	}
	return out
}
