package diagnostics

import (
	"fmt"
	"strings"

	"github.com/garvmotwani/DevDoctor/internal/project"
)

// dockerfileNames are the files that can give a directory a Docker build
// context. A .dockerignore applies to that context, so it is only meaningful
// next to one of them. Only a Dockerfile proves the context is this directory;
// a compose file may declare its build context somewhere else, which is why the
// rule words the two cases differently.
var dockerfileNames = []string{"Dockerfile", "docker-compose.yml", "compose.yml", "compose.yaml"}

// missingDockerIgnore implements DOCKER-001: a Docker build lives here but no
// .dockerignore filters what is sent to the daemon.
//
// Only presence is checked. The rule does not read the Dockerfile's COPY lines,
// so it cannot say whether a given file ends up in an image; it says what is
// certain — without a .dockerignore, every file in the directory is part of the
// build context. That is a warning only when a local env file is part of it,
// because then a secret reaches the daemon and a broad COPY can bake it into a
// layer. Otherwise it is information about build size and cache churn.
func missingDockerIgnore(rep project.Report) []Diagnostic {
	files := presentOf(rep, dockerfileNames...)
	if len(files) == 0 || rep.Present[".dockerignore"] {
		return nil
	}

	// The files whose presence turns a large context into an exposure risk.
	secrets := presentOf(rep, append([]string{".env"}, localEnvFiles...)...)

	severity := SeverityInfo
	title := "Docker build context is not filtered"
	evidence := fmt.Sprintf("%s exists; .dockerignore does not exist.", strings.Join(files, ", "))
	if len(files) > 1 {
		evidence = fmt.Sprintf("%s are present; .dockerignore does not exist.", strings.Join(files, ", "))
	}

	// Only a Dockerfile makes "this directory is the build context" a fact. A
	// compose file may build elsewhere, and the rule never reads it, so the
	// finding stays information: it says what a build here would send, not
	// what one does send.
	var description string
	if rep.Present["Dockerfile"] {
		if len(files) == 1 {
			description = "This directory contains a " + files[0]
		} else {
			description = "This directory contains Docker build files (" + strings.Join(files, ", ") + ")"
		}
		description += " but no .dockerignore, so Docker sends every file here to the build daemon as the build context. " +
			"That makes builds slower and invalidates the cache whenever an unrelated local file changes."
	} else {
		description = "This directory contains " + strings.Join(files, ", ") + " but no .dockerignore. " +
			"A compose file may declare its build context elsewhere, and DevDoctor did not read it, so this is not a claim that a build " +
			"sends every file here. If a build does run with this directory as its context, the daemon receives all of it, which makes " +
			"builds slower and invalidates the cache whenever an unrelated local file changes."
	}

	if len(secrets) > 0 {
		verb := "is"
		if len(secrets) > 1 {
			verb = "are"
		}
		if rep.Present["Dockerfile"] {
			severity = SeverityWarning
			description += " " + strings.Join(secrets, ", ") + " " + verb +
				" part of that context too, so any COPY instruction that takes the directory can put local " +
				"configuration into an image layer. DevDoctor read file names only, not the values."
			evidence += " Local env files in the build context: " + strings.Join(secrets, ", ") + "."
		} else {
			// The exposure is real only under the unproven assumption that a
			// build uses this directory as its context, so it stays info.
			description += " " + strings.Join(secrets, ", ") + " " + verb + " in the directory, so a build that used it as its context " +
				"and a COPY instruction that takes the directory could put local configuration into an image layer. " +
				"DevDoctor read file names only, not the values."
			evidence += " Local env files in the directory: " + strings.Join(secrets, ", ") + "."
		}
	}

	return []Diagnostic{{
		ID: "DOCKER-001",
		Explanation: "The rule reports a directory that has a Docker build file but no .dockerignore. " +
			"It reads neither the Dockerfile nor a compose file, so it cannot tell whether an image actually copies a given file, " +
			"and a compose file may build from another directory. With a Dockerfile the finding is about what the build context provably contains; " +
			"with only a compose file it is information about what a build here would send.",
		Severity:    severity,
		Title:       title,
		Description: description,
		Evidence:    evidence,
		// No SuggestedFix: writing .dockerignore is a file creation, and
		// which paths a project wants excluded is its author's decision.
	}}
}

// dockerIgnoreMissesEnv implements DOCKER-002: a .dockerignore exists but does
// not exclude a local env file, so it protects less than its presence suggests.
//
// DOCKER-001 reports a missing filter; this one reports an ineffective filter,
// which is the more dangerous of the two because nothing looks wrong. Only the
// project root's .dockerignore is read, because that is the file Docker uses for
// a build there, and only its pattern lines. What a COPY instruction actually
// picks up is still unproven, and a compose file may build from another
// directory, exactly as in DOCKER-001 — hence the same quiet path for a
// compose-only directory.
func dockerIgnoreMissesEnv(rep project.Report) []Diagnostic {
	if !rep.Present[".dockerignore"] {
		return nil
	}
	buildFiles := presentOf(rep, dockerfileNames...)
	if len(buildFiles) == 0 {
		return nil
	}
	secrets := presentOf(rep, append([]string{".env"}, localEnvFiles...)...)
	var exposed []string
	for _, name := range secrets {
		if !rep.DockerIgnores(name) {
			exposed = append(exposed, name)
		}
	}
	if len(exposed) == 0 {
		return nil
	}

	severity := SeverityInfo
	// The title states only what the ignore file proves. The description adds
	// the build-context consequence, and only when a Dockerfile makes it a
	// fact.
	title := ".dockerignore does not exclude local env files"
	evidence := fmt.Sprintf(".dockerignore exists and does not exclude %s; %s.",
		strings.Join(exposed, ", "), strings.Join(buildFiles, ", ")+" exists")
	if len(buildFiles) > 1 {
		evidence = fmt.Sprintf(".dockerignore exists and does not exclude %s; build files present: %s.",
			strings.Join(exposed, ", "), strings.Join(buildFiles, ", "))
	}

	var description string
	if rep.Present["Dockerfile"] {
		severity = SeverityWarning
		description = "This directory has a Dockerfile and a .dockerignore, but that file does not exclude " +
			strings.Join(exposed, ", ") + ". A build here still sends these files to the daemon as part of the build context, " +
			"so a COPY instruction that takes the directory can put local configuration into an image layer. " +
			"DevDoctor read the ignore patterns and file names only, not the values."
	} else {
		description = "This directory has a compose file and a .dockerignore, but that file does not exclude " +
			strings.Join(exposed, ", ") + ". A compose file may declare its build context elsewhere and DevDoctor did not read it, " +
			"so this is not a claim that a build sends these files. If a build does run with this directory as its context, " +
			"a COPY instruction that takes the directory can put local configuration into an image layer. " +
			"DevDoctor read the ignore patterns and file names only, not the values."
	}

	return []Diagnostic{{
		ID: "DOCKER-002",
		Explanation: "The rule reads the pattern lines of the project root's .dockerignore with the same matcher used for Git ignore files, " +
			"and asks whether each local env file is excluded. It reads no Dockerfile and no compose file, so it cannot tell whether a COPY " +
			"instruction actually picks the file up; a pattern shape it cannot evaluate is treated as not excluding.",
		Severity:    severity,
		Title:       title,
		Description: description,
		Evidence:    evidence,
		// No SuggestedFix: editing .dockerignore is a file edit, and which
		// paths a project excludes from a build is its author's decision.
	}}
}

// installedDirs are the directories a package manager fills with third-party
// code. They are reproducible from the manifest, so committing them is never
// intended.
var installedDirs = []string{"node_modules", ".venv", "venv"}

// installedDirsNotIgnored implements GIT-002: a Git working tree contains an
// installed-dependency directory that its ignore files do not cover.
//
// Warning, because the consequence is permanent: an ordinary `git add -A` puts
// tens of thousands of files into a commit, and once they are in the history
// they stay there. Like the other ignore rules it reads only pattern lines and
// stays silent when an ignore file could not be read.
func installedDirsNotIgnored(rep project.Report) []Diagnostic {
	if !rep.Present[".git"] || rep.IgnoreIncomplete {
		return nil
	}
	var exposed []string
	for _, dir := range installedDirs {
		// IgnoresDir, not Ignores: `node_modules/` is a directory-only
		// pattern and must count as covering the directory.
		if rep.Present[dir] && !rep.IgnoresDir(dir) {
			exposed = append(exposed, dir)
		}
	}
	if len(exposed) == 0 {
		return nil
	}
	return []Diagnostic{{
		ID: "GIT-002",
		Explanation: "The rule checks whether the installed-dependency directories exist and asks the project's Git ignore files whether they are covered, " +
			"honouring directory-only patterns such as node_modules/. " +
			"No Git command is run and the repository index is not read, so it reports what the ignore files declare, not what is already committed. " +
			"It stays silent when an ignore file cannot be read.",
		Severity: SeverityWarning,
		Title:    "Installed dependency directories are not ignored by Git",
		Description: "These directories hold downloaded third-party code that is rebuilt from the manifest, and this Git working tree is not told to ignore them. " +
			"A commit that adds every file copies all of it into the repository, where it stays in the history and makes every clone larger. " +
			"If they were committed already, ignoring them now stops only new commits.",
		Evidence: fmt.Sprintf("Present in a Git working tree, not ignored: %s.", strings.Join(exposed, ", ")),
		// No SuggestedFix: editing .gitignore is a file change, and removing
		// files from history is the author's decision.
	}}
}
