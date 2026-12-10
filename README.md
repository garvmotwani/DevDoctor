# DevDoctor

[![CI](https://github.com/garvmotwani/DevDoctor/actions/workflows/ci.yml/badge.svg)](https://github.com/garvmotwani/DevDoctor/actions/workflows/ci.yml)

A local-first developer diagnostics tool for finding setup problems before they
become debugging sessions. DevDoctor combines a fast Go CLI, machine-readable
JSON, and a private browser dashboard — all without uploading project data.

![DevDoctor dashboard preview](assets/dashboard-preview.svg)

## Why DevDoctor?

New projects often fail for ordinary, hard-to-spot reasons: dependencies were
not installed, a local environment variable is missing, a lockfile conflicts
with another package manager, or a development port is already occupied.
DevDoctor gathers local evidence and explains the likely cause with a safe
suggested next step. It never executes a fix automatically.

### Highlights

- **Local-first by design.** No project data leaves the machine; the dashboard
  binds only to `127.0.0.1`.
- **Security visibility without reading secrets.** `.env` values are discarded
  during parsing, so they cannot appear in terminal output, JSON, or the
  dashboard. Files that Git is not told to ignore — `.env`, local env files and
  private-key-shaped names — are reported as warnings, because an ordinary
  commit could publish them. DevDoctor never reads file contents to look for
  secrets, and never claims a vulnerability it cannot prove.
- **Practical stack insight.** Detects Go, Node.js, Python, Docker, Git, common
  frameworks, package managers, and occupied development ports. Tool checks are
  scoped to the project: only the toolchains its own files require are looked
  up, so a Go module is never told about Docker. A required tool that is not
  installed is reported as a warning, not left for you to notice in a side
  panel.
- **Automation-ready.** Text, JSON, and documented exit codes support both
  human workflows and CI scripts.

## Install

Tagged releases are built by CI (`.github/workflows/release.yml`): pushing a
`v*` tag publishes archives for Windows, macOS and Linux on `amd64` and
`arm64`, each with a `checksums.txt` beside it. Before anything is published,
CI unpacks every archive on a runner of the same platform and checks
`--version` and one fixture scan there, so archives are tested where they run
and not only where they are built. Download one from the
[releases page](https://github.com/garvmotwani/DevDoctor/releases), unpack it
and put `devdoctor` on your `PATH`. The archive's binary reports the version it
was released as. With Go 1.21+ installed, the same binary can be installed
without downloading an archive:

```bash
go install github.com/garvmotwani/DevDoctor@latest
```

The module is named after its repository for exactly this reason, so the
import path in `go.mod` and the install path are the same string.

## Quick start

Prerequisite: [Go 1.21+](https://go.dev/dl/). Running from source needs nothing
else.

```bash
git clone https://github.com/garvmotwani/DevDoctor.git
cd DevDoctor
go run .
```

To open the local dashboard:

```bash
go run . serve
```

DevDoctor prints a loopback URL such as `http://127.0.0.1:8081`. Open it in a
browser, then press `Ctrl+C` in the terminal when you are done.

## Architecture

```mermaid
flowchart LR
    A[CLI or dashboard request] --> B[Project and machine scanners]
    B --> C[Evidence report]
    C --> D[Deterministic diagnostic rules]
    D --> E[Text CLI]
    D --> F[JSON report]
    D --> G[Local dashboard]
```

Scanners collect facts; rules interpret those facts. Rendering is separate,
which keeps the results consistent across every interface and makes rules easy
to test.

## Status

| Phase | Feature                                  | State    |
| ----- | ---------------------------------------- | -------- |
| 0     | Project scaffold, runnable CLI           | done     |
| 1     | System info (OS, architecture)           | done     |
| 2     | Developer tool detection                 | done     |
| 3     | Project detection                        | done (tests included) |
| 4     | Diagnostic rule engine                   | done (tests included) |
| 5     | Environment variable diagnostics         | done (tests included) |
| 6     | Subcommands, JSON output, exit codes     | done (tests included) |
| 7     | Port and process diagnostics             | done (tests included) |
| —     | Project intelligence (package.json facts)| done (tests included) |
| —     | Actionable project health (scripts, Node.js versions) | done (tests included) |
| —     | Dashboard usability (filters, health summary) | done (tests included) |
| —     | Go project support (`go.mod`, toolchain check) | done (tests included) |
| —     | Declared database vs. listening port (`DB-001`) | done (tests included) |
| —     | Security visibility (`SEC-001`–`SEC-004`) | done (tests included) |
| —     | Required toolchain check (`TOOL-001`)    | done (tests included) |
| —     | Declared package manager vs. lockfile (`DEP-003`) | done (tests included) |
| —     | macOS port and process inspection        | done (tests included) |
| —     | Git repository discovery above the scan  | done (tests included) |
| —     | CI output and failure threshold (`--format github`, `--fail-on`) | done (tests included) |
| —     | Tagged releases with prebuilt binaries   | done |
| —     | JSON `schemaVersion` and its compatibility promise | done (tests included) |
| —     | Docker build-context filter coverage (`DOCKER-002`) | done (tests included) |

## Commands

```bash
# scan the current directory (default, human-readable text)
go run .

# same scan as one JSON document
go run . --json

# same scan, with each rule's explanation of how it decided
go run . --explain

# print the version and exit without scanning
go run . --version

# scan a specific project directory
go run . scan ./some-project

# scan a specific directory and emit JSON
go run . scan --json ./some-project

# open the local browser dashboard (the printed URL uses a free port from 8080–8089)
go run . serve ./some-project

# one annotation per finding, for a pull request's checks view
go run . --format github

# fail on errors only, whatever the warnings say
go run . --fail-on error
```

`--json`, `--explain` and `--version` are accepted before or after `scan`.
`--version` prints `DevDoctor v<version>` and exits immediately — it resolves
no path and runs no checks, so it answers from anywhere. Release builds pin
that version from the tag with `-ldflags "-X main.Version=…"`. Unknown
subcommands, unknown flags and extra positional arguments are rejected with a
short usage message instead of being guessed at.

`--explain` adds a short paragraph to every diagnostic saying how that rule
reached its conclusion and what it deliberately did not inspect. The text is
written beside the rule in the source, so it is identical on every run and
costs no network or model call; the dashboard shows the same text behind a
`How this was decided` disclosure, and JSON always carries it as
`explanation`, whether or not the flag was used.

`--format` chooses the output form: `text` (the default), `json`, or
`github`, which writes GitHub Actions workflow commands — one `::warning` or
`::error` per finding with the rule ID in the title, plus a `::notice`
summary — so a finding appears in a pull request's checks view instead of
only in a log. It uploads nothing and runs nothing; `--json` is shorthand for
`--format json`, and asking for two different formats at once is a usage
error rather than a guess. `--fail-on` sets the lowest severity that still
exits `1` (`info`, `warning`, the default, `error` or `none`), so a workflow
can keep the report while deciding for itself what counts as a failure.

## Local dashboard

`devdoctor serve [directory]` provides a browser UI with the same report as
the CLI, including a refreshable dashboard and a `GET /api/report` JSON
endpoint. It binds only to a `127.0.0.1` loopback address, so it is accessible from the
local machine only and sends no project data over the network. If port 8080
is occupied, DevDoctor tries the next available port through 8089 and prints
the exact URL to open.

Every scan is re-collected on each page load, so the dashboard always shows
current evidence rather than a cached snapshot. The page itself arrives
before the scan runs — it shows a scanning state and fills in the results as
soon as they are ready — so a reload never sits on a blank tab. The results
come from a `GET /report` HTML fragment that the page inserts, and
`GET /api/report` returns the same scan as JSON; with JavaScript disabled,
`/?scan=1` renders the finished report in a single response. The page keeps
its CSS and JavaScript inline — no external assets, fonts or scripts are
fetched.

- **Health summary.** A plain-language sentence sits above the count cards:
  "Project looks healthy" when there are no warnings or errors, otherwise
  "2 warnings and 1 error need attention". Informational notes stay visible in
  their own count and are never described as problems.
- **Filters.** `All`, `Warnings`, `Information`, `Dependencies`, `Environment`,
  `Security`, `Node.js`, `Ports`, `Developer tools`, `Git`, `Python`, `Go` and
  `Project configuration` narrow the diagnosis list in the browser; `All`
  restores everything. Categories come from diagnostic ID prefixes
  (`DEP-`/`DB-`, `ENV-`, `SEC-`, `NODE-`/`SCRIPT-`, `PORT-`/`PROC-`, `TOOL-`,
  `GIT-`, `PY-`, `GO-`, `PKG-`), so a rule's category is never hand-written in
  the UI.
- **Developer tools.** The tools panel lists only what the scanned project
  needs: a `go.mod` or top-level `.go` files check Go, `package.json` and the
  Node.js lockfiles check Node.js plus the package manager those lockfiles
  name, Python manifests check Python and pip, a `Dockerfile` or Compose file
  checks Docker, and a Git working tree checks Git. A required tool that is
  missing still appears, marked not found — that absence is the finding. A
  directory with no recognizable project files reports no required tools
  rather than an inventory of the machine.
- **Rescan.** The `Rescan` button re-runs the scan and swaps in the new
  results in place, showing the same scanning state as a page load. It never
  runs a fix, edits project files, or stops a process; DevDoctor labels it
  "Rescan" rather than suggesting continuous monitoring.
- **How a finding was made.** Every diagnostic carries a short explanation of
  the rule's own reasoning and its blind spot — for example that `SEC-002`
  reads file names and never contents. It sits behind a `How this was decided`
  disclosure under the diagnostic, so the list stays scannable; `--explain`
  prints the same text in the terminal.
- **Copy-only fixes.** Diagnostics that carry a suggested fix show a
  `Copy fix` button beside the command. It copies the exact string the rule
  produced, using the clipboard API with a fallback that selects the text.
  DevDoctor never executes a suggested command, and no button appears when a
  diagnostic has no fix.
- **Copy the report.** A `Copy report` button copies the same plain text the
  command line prints, including each rule's reasoning. That text is rendered
  on the server by the CLI's own renderer and shown behind a `Show plain text`
  disclosure, so the page and the terminal cannot drift apart; with no
  clipboard access the disclosure opens and the text is selected instead.

## Project intelligence

For Node.js projects, DevDoctor safely reads the small diagnostic subset of
`package.json`: the declared Node.js engine, declared package manager,
well-known framework dependencies (Next.js, Vite, React, Vue, Angular and
Svelte), and **script names only**. A script body can contain tokens or
machine-specific paths, so commands are never stored, printed or sent
anywhere. Dependency version strings and unrelated manifest content are not
included in the report.

Recognized scripts (`dev`, `start`, `build`, `test`) are summarized as a
project fact, for example `scripts — dev, build, test`.

For Python projects, dependency *names* are read from `requirements.txt`,
`pyproject.toml` and `Pipfile`: PEP 621 `[project] dependencies`, optional
dependency groups, Poetry's dependency tables and Pipfile's `[packages]`
sections. Version specifiers, extras, environment markers, URLs and hashes are
discarded, and only the tables that hold dependencies are consulted — a project
named `redis` does not become a Redis dependency. Names are normalized the way
PEP 503 defines (case-insensitive, `.` `_` `-` interchangeable) so a rule can
compare them with a fixed list of client libraries.

For Go projects, only the `module` and `go` directives are read from `go.mod`,
and they appear as `Go module — github.com/you/project` and `Go version — 1.22`.
A `require` directive is reduced to a single yes/no answer — whether the module
requires anything at all — and the required module paths and versions are
dropped. `replace` directives and `go.sum` entries are never parsed or stored,
and none of that evidence can leak into a report.

## Project health checks

These checks run on the evidence the scan collected, deterministically and
offline:

| ID           | Level   | What it reports                                                    |
| ------------ | ------- | ------------------------------------------------------------------ |
| `PKG-001`    | error   | `package.json` exists but is not valid JSON                        |
| `DEP-001`    | warning | dependencies are declared but `node_modules` is missing            |
| `DEP-002`    | warning | lockfiles for more than one package manager                        |
| `DEP-003`    | warning | `packageManager` names a different manager than the only lockfile  |
| `SCRIPT-001` | warning | `package.json` declares none of `dev`, `start`, `build` or `test`   |
| `SCRIPT-002` | info    | a `build` script but no `test` script                              |
| `NODE-001`   | warning | the installed Node.js does not satisfy `engines.node`              |
| `NODE-002`   | info    | `engines.node` uses a range shape DevDoctor does not evaluate       |
| `GO-001`     | warning | the installed Go is older than the `go` directive in `go.mod`       |
| `GO-002`     | info    | `.go` files at the top level but no `go.mod`                        |
| `GO-003`     | warning | `go.mod` requires modules but `go.sum` is missing                   |
| `PY-001`     | info    | a Python dependency file exists but no virtual environment          |
| `GIT-001`    | info    | a project marker exists but no Git repository contains the directory |
| `GIT-002`    | warning | `node_modules` or a virtual environment is not ignored by Git       |
| `DOCKER-001` | info    | a Docker file exists but no `.dockerignore`                         |
| `DOCKER-002` | warning | `.dockerignore` does not exclude a local env file                   |
| `ENV-001`    | warning | an example env file exists but `.env` does not                      |
| `ENV-002`    | warning | a variable declared in the example env file is missing from `.env`  |
| `ENV-003`    | warning | a variable in `.env` is declared with an empty value                |
| `ENV-004`    | warning | a `.env` line is not a `NAME=value` pair                            |
| `ENV-005`    | warning | `.env` sits in a Git working tree that does not ignore it           |
| `ENV-006`    | info    | a variable is set in `.env` but missing from the example env file   |
| `SEC-001`    | warning | the example env file carries a value for a credential-shaped name   |
| `SEC-002`    | warning | a private-key-shaped file is not ignored by Git                     |
| `SEC-003`    | warning | `.env.local` or another local env file is not ignored by Git        |
| `SEC-004`    | info    | `package.json` declares no dependency vulnerability check           |
| `DB-001`     | info    | a declared database client's default port is idle                   |
| `TOOL-001`   | warning | the project requires a tool that is not installed                   |

`SCRIPT-001` is a warning because there is no obvious way to run the project,
not because the project is broken: libraries legitimately ship without these
scripts. `SCRIPT-002` is information only, since tests may live in CI or a
separate workspace. Neither rule invents a script for you.

The `.env` rules report variable names and line numbers only, never values.
`ENV-005` compares the file against `.gitignore` and `.git/info/exclude`, and it
stays silent when either file cannot be read, so it never calls a `.env`
unprotected without evidence. It carries no fix command: editing `.gitignore`
is a file edit, which DevDoctor does not make.

The example env file may be named `.env.example`, `.env.sample` or
`.env.template`. All three are recognized, and when a project ships more than
one the first name in that order is the one read, so the comparison is always
against the most conventional file present. `ENV-002` reads that file and
`.env` together, so it can only list a name the example declares; `ENV-006`
reads the same pair the other way round and lists names that `.env` sets but
the example never mentions. That second direction is information rather than a
warning because a forgotten setting and a machine-local override look identical
from names alone. Every message names whichever file was actually read.

Git is a repository property, not a directory property: scanning `apps/web`
inside a checkout is still scanning a tracked tree. DevDoctor looks in each
parent directory for the `.git` entry, reads the ignore files between that
repository root and the scanned directory — the root's `.git/info/exclude`,
then each `.gitignore` from the root down — and matches every pattern relative
to the ignore file that declared it. A pattern without a separator matches a
name at any depth, one with a separator is anchored where its file lives, and
a pattern written for another directory cannot hide a file here. The project
facts say where the repository root is when it is above the scanned
directory, and anything DevDoctor cannot interpret is treated as not ignoring,
so a blind spot never becomes a warning. Directory-only patterns (`node_modules/`)
are honoured when the question is about a directory, which is what `GIT-002`
asks: an installed-dependency directory (`node_modules`, `.venv`, `venv`) that
the ignore files do not cover would be copied into the repository by an
ordinary `git add -A`, and files stay in the history once committed. Like the
other ignore rules, it reads pattern lines only and says nothing when an ignore
file could not be read.

`DOCKER-001` is about the build context. With a `Dockerfile`, Docker sends every
file in the directory to the daemon when it builds, so the finding is
information about build size and cache churn — and a warning when a local env
file is part of that context, because a `COPY` that takes the directory can then
put local configuration into an image layer. A compose file alone proves nothing
of the sort: it may build from another directory, and the rule does not read it.
That case is information, saying what a build here *would* send, never that one
does. The rule reads neither file, so it does not claim an image contains a
given file; it reports what the context provably holds.

`DOCKER-002` covers the filter that exists but misses the point: a
`.dockerignore` at the project root that does not exclude `.env` or a local env
file. Docker's pattern language matches Git's for the shapes DevDoctor
evaluates, so the same matcher is used, including `**/` and `!` exceptions; a
pattern it cannot interpret counts as not excluding. Like `DOCKER-001` it never
reads the `Dockerfile` or a compose file, and a compose-only directory is
information rather than a warning because no build context was proven.

### Suppressing a rule

DevDoctor's findings are meant to be defensible, but a project can still decide
that a rule does not apply to it. A `.devdoctorignore` file at the project root
lists rule IDs to leave out, one per line; `#` starts a comment and anything
after an ID is ignored:

```text
# .devdoctorignore
GIT-001        vendor checkout, tracked elsewhere
PORT-001       this machine always has 8080 held
```

A listed rule produces no diagnostic and does not affect the exit code. The
report never hides that something was removed: the text report prints
`Suppressed by .devdoctorignore: GIT-001`, the dashboard shows the same line
under the health summary, and JSON carries a `suppressed` array of the IDs that
actually matched. An ID that matched nothing is not named, because it changed no
output. Only the IDs are read — the reasons written beside them stay in the file
and are never stored or printed.

### Security checks

The `SEC-` rules report exposed configuration, not vulnerabilities. Each one
states the fact it saw and nothing more:

- `SEC-001` reads the example env file and lists credential-shaped names (`*SECRET*`,
  `*TOKEN*`, `*PASSWORD*`, `*_KEY`, …) that hold something other than an
  obvious placeholder. Example files are meant to be committed, so a real value
  there is already shared; the fix is a placeholder plus rotating the value.
- `SEC-002` lists private-key-shaped names at the project root (`.pem`, `.key`,
  `.p12`, `.pfx`, `.jks`, `id_rsa`, `id_ed25519`, …) that the ignore files do
  not cover. Names suggesting public material (`*cert*`, `*public*`, `*.pub`,
  CA chains) are excluded, and no file contents are read.
- `SEC-003` is `ENV-005` widened to `.env.local`, `.env.development`,
  `.env.production` and `.env.staging`, which hold real values while
  `.env.example` is the file meant to be shared.
- `SEC-004` notes a Node.js project with no `audit` script and no audit tool
  dependency, and suggests `<package manager> audit` only when one lockfile
  identifies the manager. It is information: an audit usually runs in CI, and
  the check itself needs an advisory database, which DevDoctor does not contact.

That boundary is deliberate. Dependency CVEs, secret patterns inside source
files and static analysis of code all need either the network or the file
contents, and both are outside what this tool reads — so it says what it
observed rather than guessing. `SEC-001`, `SEC-002` and `SEC-003` carry no fix
command for the same reason: the remedy is a file edit or a key rotation at the
provider, which DevDoctor never performs.

### Supported `engines.node` ranges

DevDoctor evaluates only the shapes needed to state a practical Node.js
requirement:

| Written    | Meaning                                              |
| ---------- | ---------------------------------------------------- |
| `20`       | any Node.js 20.x                                     |
| `20.11`    | any Node.js 20.11.x                                  |
| `20.11.0`  | exactly 20.11.0                                      |
| `>=20`     | Node.js 20 or newer                                  |
| `>=20 <23` | Node.js 20 up to, but not including, 23              |
| `^20.0.0`  | Node.js 20.x (at least 20.0.0, below 21.0.0)         |
| `~20.11.0` | Node.js 20.11.x (at least 20.11.0, below 20.12.0)    |

Space-separated conditions combine with AND, as in npm. Everything else — `||`
ranges, wildcards like `20.x`, tags like `latest`, hyphen ranges and partial
comparators — is reported as `NODE-002` informational instead of being
guessed at: a false "your Node.js is too old" warning is worse than an honest
"not evaluated".

The installed version comes from the tool check (`node --version`), carried in
the project report, so `NODE-001` never runs a command itself. It stays silent
when Node is absent or its version cannot be read, and compares the numeric
major.minor.patch only (a prerelease or build suffix is ignored).

### Go module checks

The `go` directive names a minimum language version, so `GO-001` warns only when
the installed toolchain is older than the declared version — a newer Go satisfies
`go 1.22` and stays quiet. The installed version comes from `go version`, carried
in the report, so the rule executes nothing. Directives that are not plain
numbers (`1.24rc1`) are not evaluated rather than guessed at, and `GO-002`
reports loose top-level `.go` files without a module as information: a scratch
program is legitimate, but Go commands there behave differently than expected.
`GO-003` warns when `go.mod` requires modules but the module root has no
`go.sum`: Go verifies module checksums against that file and fails with
"missing go.sum entry" once the module cache is cold, which is exactly what a
fresh clone or a CI container starts with. A module with no requirements has
nothing to record, and a vendored module builds from `vendor/modules.txt`
without consulting `go.sum`, so both stay quiet.

### Declared databases

`DB-001` joins the two halves of a scan: a manifest names a known database
client and the port scan found nothing listening on that client's default port
(`5432`, `3306`, `6379`, `27017`). Names come from `package.json` (`pg`,
`mysql2`, `ioredis`, `mongoose`, …) or from the project's Python manifests
(`psycopg2`, `pymysql`, `pymongo`, `redis`, …). It is information only, because
a remote database, a container, a non-default port or a service that starts on
demand are all ordinary setups. The rule stays silent when port inspection was
itself limited — absence of a listener is only evidence if listeners could be
seen at all — and it names the manifest it matched, so the evidence points at
the file to look at.

### Required toolchain

The developer-tool checks are not a machine inventory: the list is chosen from
the project's own files, so a `package.json` project checks Node.js and npm, a
`go.mod` checks Go, a `Dockerfile` checks Docker, and a directory with none of
those checks nothing. `TOOL-001` turns a missing required tool into a warning,
because nothing in that project can be installed, built or run without it — a
finding the tools panel showed but the summary used to call healthy. It names
the command (`node`, `go`, `docker`) and never a path, and it says nothing when
a tool is present but its version output was unreadable: the executable exists,
which is a different situation from absent.

`DEP-003` compares the `packageManager` field in `package.json` with the
manager a single lockfile implies. A project declaring `pnpm@9` beside a
`package-lock.json` installs two different trees depending on whether the
declaration or the lockfile is followed. Only the name is compared — the
version and integrity hash are ignored — and the rule stays silent when there
is no lockfile, when there are several (that is `DEP-002`), or when the field
names something DevDoctor cannot match to a lockfile. While such a
contradiction stands, no rule suggests a manager-specific install or audit
command, because either one would be a guess.

## Build

```bash
go build -o devdoctor .
```

## Test

```bash
go test ./...
```

Project and environment detection are tested against in-memory filesystems
(`fstest.MapFS`), so tests never touch the real disk. The one exception is the
walk up to a Git repository root, which has to read real parent directories:
those tests build and remove a temporary repository instead. The CLI layer is
tested with temporary directories and a stubbed tool check, so it never runs
version commands either.

## Continuous integration

GitHub Actions runs the following on every push and pull request:

```bash
go test ./...
go vet ./...
go build ./...
```

This keeps the command-line tool and its local dashboard buildable as the rule
set grows.

A `v*` tag additionally runs `.github/workflows/release.yml`, which re-runs the
tests on the tagged commit, cross-compiles Windows, macOS and Linux binaries for
`amd64` and `arm64`, and attaches the archives plus a `checksums.txt` to a
GitHub release. Nothing is published for an untagged commit.

## Exit codes

DevDoctor is usable from scripts and CI because the exit code reflects what it
found, not just whether it ran:

| Code | Meaning                                                                 |
| ---- | ----------------------------------------------------------------------- |
| 0    | Scan completed, nothing at or above the `--fail-on` level was reported  |
| 1    | Scan completed, something at or above `--fail-on` was reported          |
| 2    | Invalid usage, invalid path, or the scan/runtime itself failed          |

Informational diagnostics (for example `GIT-001`, a note that the directory is
not a Git repository) are shown but do not count as problems, so a run that
reports only information still exits `0`. That default is the `--fail-on
warning` level: `--fail-on error` ignores warnings as well, `--fail-on info`
counts notes too, and `--fail-on none` always exits `0` for a scan that ran,
which lets a workflow report findings without failing the build.

```bash
go run . scan ./some-project
echo $?   # 0 when clean, 1 when something needs attention
```

Errors that prevent a scan from happening at all — bad flags, a directory that
does not exist, a path that is a file — are written to stderr and exit `2`.

## JSON output

`--json` prints a single JSON object on stdout and nothing else. It contains:

- `version` — the DevDoctor version
- `schemaVersion` — the version of this document's shape, currently `1`; it changes only for a breaking change, as described below
- `root` — the absolute path that was scanned
- `system` — `os` and `architecture`
- `tools` — `name`, `status` (`ok`, `not_found`, `error`) and `version` when known, for the tools the scanned project requires
- `ports` — occupied development ports as `port`, `protocol`, and `process`/`pid` when readable
- `facts` — project facts as `label` and `detail`
- `diagnostics` — `id`, `severity`, `title`, `description`, `explanation`, `evidence`, `suggestedFix`
- `suppressed` — rule IDs that `.devdoctorignore` removed from this run
- `summary` — counts for `info`, `warnings` and `errors`

The document is deterministic: the same inputs produce byte-identical output,
fields always appear in the same order, and empty collections are `[]` rather
than `null`.

### JSON compatibility

`schemaVersion` describes the document's shape; `version` is the DevDoctor
release you are running, and the two move independently. Version `1` makes three
promises:

- **Additions do not bump it.** A new top-level field, a new kind of entry
  inside a collection, a new diagnostic ID or a new suggested fix can appear in
  a `1` document at any time. A consumer should ignore fields and values it does
  not recognize instead of rejecting the document.
- **Existing fields stay put.** A field that exists today keeps its name, JSON
  type and meaning, collections keep their element shape, and the top-level keys
  keep the order listed above.
- **Breaking changes bump it.** Removing or renaming a field, changing its type,
  or changing what one of its values means increments `schemaVersion`. Adding a
  severity beyond `info`, `warning` and `error` is such a change, because a
  consumer that switches on severity would no longer cover every case.

Wording is not part of the contract: titles, descriptions, evidence and
explanations are written for a person and are reworded without a version bump.
Parse the rule `id` and `severity`, not the prose beside them.

**JSON safety guarantee:** `.env` values are never stored, so they cannot be
emitted. The scanner parses environment files into variable *names*, empty
declarations and malformed line *numbers* only; the same rule applies to text
and JSON output alike. Tool paths and underlying tool errors are also omitted —
they describe the local machine, not the project.

```bash
go run . --json | grep -c 'SECRET'   # 0 unless the word is in a variable name
```

## Ports and processes

DevDoctor checks a small set of development ports — `3000`, `5173`, `8000`,
`8080` plus the database defaults `3306`, `5432`, `6379` and `27017` — and
reports who owns each occupied one:

```text
[1] ℹ Port 8000 is in use
    PORT-001 (info)

    Evidence: TCP listening socket on port 8000; process: node.exe; PID: 23976
```

**DevDoctor never stops, signals or suspends a process.** It only reads and
reports. Suggesting "kill this PID" would be dangerous advice: the process may
be your own dev server, a database you want running, or something the system
needs. A busy port is therefore reported as *information*, not a warning, and
it does not change the exit code on its own. It becomes a problem only when
something fails to bind, which is a question DevDoctor answers in a later
phase, not one it guesses at now.

How the information is obtained differs by platform — the operating systems
really do expose this differently:

| OS      | Mechanism                                                    |
| ------- | ------------------------------------------------------------ |
| Windows | `netstat -ano -p tcp` for listening sockets and PIDs, `tasklist /FO CSV /NH` for process names |
| Linux   | `/proc/net/tcp` and `/proc/net/tcp6` for sockets, `/proc/<pid>/fd` to match a socket inode to its owner, `/proc/<pid>/comm` for the name |
| macOS   | `lsof -nP -iTCP -sTCP:LISTEN` for listening sockets, PIDs and process names |
| other   | not implemented; the scan says so (`PROC-001`) instead of claiming no ports are in use |

Windows has no `/proc`, and the IP Helper API that holds the same data needs
cgo. Linux has `/proc` but `ss`, `netstat` and `lsof` are optional packages, so
DevDoctor reads the kernel files directly and runs no external program there.
macOS also has no readable socket table without cgo, but it ships `lsof`, which
needs no elevation to see your own processes; a sandbox that denies it is
reported as a limitation rather than as an idle machine.

Two boundaries are respected on purpose:

- **Permissions.** A standard user cannot see other users' processes. Those
  ports are still reported, with the PID if it is known and an explicit note
  that the name could not be read. DevDoctor reports the limit; it does not ask
  for root or an administrator prompt to get around it.
- **Privacy.** Only the process *name* is read. Command lines are not: they
  routinely contain tokens, connection strings and passwords, and a
  diagnostics report must not copy those into a terminal or a JSON document.

```bash
go run . scan --json . | grep -A2 '"ports"'
```

## Principles

- Go standard library first; no dependencies without a compelling reason.
- Deterministic diagnostics before any AI features.
- Never print secret values (e.g. from `.env`).
- Every suggested fix is displayed before it could ever be executed.
- No process is ever stopped. Port and process diagnostics are read-only, and
  no rule in this phase produces a fix command at all.
- Package-manager fixes are suggested only when one lockfile identifies a
  single manager; DevDoctor never guesses between npm, pnpm, Yarn, or Bun.
- One source of truth: the CLI renders what the rules produced and never
  re-derives a problem of its own.
