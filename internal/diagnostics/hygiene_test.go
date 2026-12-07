package diagnostics

import (
	"strings"
	"testing"

	"github.com/garvmotwani/DevDoctor/internal/project"
)

func TestMissingDockerIgnore(t *testing.T) {
	cases := []struct {
		name     string
		rep      project.Report
		want     bool
		severity Severity
	}{
		// Nothing local to expose: the finding is about context size.
		{"dockerfile alone", report("Dockerfile"), true, SeverityInfo},
		{"compose file alone", report("compose.yml"), true, SeverityInfo},
		{"dockerfile and compose", report("Dockerfile", "compose.yaml"), true, SeverityInfo},
		// A local env file is in the context, so a broad COPY can bake it in.
		{"dockerfile with .env", report("Dockerfile", ".env"), true, SeverityWarning},
		{"dockerfile with a local env file", report("Dockerfile", ".env.local"), true, SeverityWarning},
		{"dockerignore present", report("Dockerfile", ".dockerignore"), false, SeverityInfo},
		{"ignored env, still filtered", report("Dockerfile", ".env", ".dockerignore"), false, SeverityInfo},
		{"no docker files", report("package.json"), false, SeverityInfo},
		{"nothing at all", project.Report{}, false, SeverityInfo},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := missingDockerIgnore(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			// No fix: creating .dockerignore is a file edit.
			wantOne(t, got, "DOCKER-001", tc.severity, "")
		})
	}
}

// TestMissingDockerIgnoreComposeOnlyDoesNotClaimAContext guards the wording: a
// compose file may build from another directory, so the rule must not say
// Docker sends this directory to the daemon. Without a Dockerfile there is no
// proven exposure either, so the finding stays information even with a .env.
func TestMissingDockerIgnoreComposeOnlyDoesNotClaimAContext(t *testing.T) {
	cases := []project.Report{
		report("compose.yml"),
		report("docker-compose.yml", "compose.yaml"),
		report("compose.yml", ".env", ".env.local"),
	}
	for _, rep := range cases {
		got := missingDockerIgnore(rep)
		wantOne(t, got, "DOCKER-001", SeverityInfo, "")
		if strings.Contains(got[0].Description, "Docker sends every file here") {
			t.Errorf("Description = %q, want it not to claim this directory is the build context", got[0].Description)
		}
		if !strings.Contains(got[0].Description, "did not read it") {
			t.Errorf("Description = %q, want it to say the compose file was not read", got[0].Description)
		}
	}
}

// TestMissingDockerIgnoreNamesTheExposedFiles keeps the evidence specific: a
// warning must say which local file is in the build context.
func TestMissingDockerIgnoreNamesTheExposedFiles(t *testing.T) {
	got := missingDockerIgnore(report("Dockerfile", ".env", ".env.local"))
	wantOne(t, got, "DOCKER-001", SeverityWarning, "")
	for _, want := range []string{".env", ".env.local"} {
		if !strings.Contains(got[0].Evidence, want) {
			t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, want)
		}
	}
}

func TestDockerIgnoreMissesEnv(t *testing.T) {
	cases := []struct {
		name      string
		rep       project.Report
		patterns  []string
		want      bool
		severity  Severity
		wantInTxt string
	}{
		// The filter covers the file, so there is nothing to report.
		{"env excluded", report("Dockerfile", ".dockerignore", ".env"), []string{".env"}, false, SeverityInfo, ""},
		{"env excluded at any depth", report("Dockerfile", ".dockerignore", ".env"), []string{"**/.env"}, false, SeverityInfo, ""},
		// A filter that exists but misses the file is the real finding.
		{"env not excluded", report("Dockerfile", ".dockerignore", ".env"), []string{"node_modules"}, true, SeverityWarning, ".env"},
		{"local env file not excluded", report("Dockerfile", ".dockerignore", ".env.local"), []string{".env"}, true, SeverityWarning, ".env.local"},
		// A `!` exception cancels an earlier match, as in Git and Docker.
		{"negation cancels the exclusion", report("Dockerfile", ".dockerignore", ".env"), []string{".env", "!.env"}, true, SeverityWarning, ".env"},
		// A directory-only pattern never covers a file of that name.
		{"directory pattern", report("Dockerfile", ".dockerignore", ".env"), []string{"node_modules/"}, true, SeverityWarning, ".env"},
		// Compose alone proves no context, so the finding stays information.
		{"compose only", report("compose.yml", ".dockerignore", ".env"), []string{"src"}, true, SeverityInfo, ".env"},
		// Without a build file, or without a filter, the other rule covers it.
		{"no build file", report(".dockerignore", ".env"), []string{"src"}, false, SeverityInfo, ""},
		{"no dockerignore", report("Dockerfile", ".env"), nil, false, SeverityInfo, ""},
		{"no env files", report("Dockerfile", ".dockerignore"), []string{"src"}, false, SeverityInfo, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.rep.DockerIgnore = tc.patterns
			got := dockerIgnoreMissesEnv(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			// No fix: editing .dockerignore is a file edit.
			wantOne(t, got, "DOCKER-002", tc.severity, "")
			if !strings.Contains(got[0].Evidence, tc.wantInTxt) {
				t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, tc.wantInTxt)
			}
		})
	}
}

// TestDockerIgnoreMissesEnvAvoidsAContextClaim keeps the compose-only wording
// honest: no Dockerfile means the build context was not proven.
func TestDockerIgnoreMissesEnvAvoidsAContextClaim(t *testing.T) {
	rep := report("compose.yml", ".dockerignore", ".env")
	rep.DockerIgnore = []string{"dist"}
	got := dockerIgnoreMissesEnv(rep)
	wantOne(t, got, "DOCKER-002", SeverityInfo, "")
	if strings.Contains(got[0].Description, "A build here still sends") {
		t.Errorf("Description = %q, want no claim that a build sends these files", got[0].Description)
	}
	if !strings.Contains(got[0].Description, "did not read it") {
		t.Errorf("Description = %q, want it to say the compose file was not read", got[0].Description)
	}
}

func TestInstalledDirsNotIgnored(t *testing.T) {
	cases := []struct {
		name    string
		rep     project.Report
		want    bool
		wantTxt string
	}{
		{"unignored node_modules", gitRepo([]string{"node_modules"}, "src"), true, "node_modules"},
		// The common directory-only pattern must count as covering it.
		{"dir-only node_modules", gitRepo([]string{"node_modules"}, "node_modules/"), false, ""},
		{"any-depth node_modules", gitRepo([]string{"node_modules"}, "**/node_modules/"), false, ""},
		{"dir-only .venv", gitRepo([]string{".venv"}, ".venv/"), false, ""},
		{"unignored .venv", gitRepo([]string{".venv"}, "node_modules/"), true, ".venv"},
		{"unignored venv", gitRepo([]string{"venv"}, "node_modules/"), true, "venv"},
		{"glob covers both", gitRepo([]string{"node_modules", ".venv"}, "node_modules/", ".venv/"), false, ""},
		{"no installed dirs", gitRepo(nil, "node_modules/"), false, ""},
		{"not a Git repository", report("node_modules"), false, ""},
		{
			name: "ignore file unreadable",
			rep: project.Report{
				Present:          map[string]bool{".git": true, "node_modules": true},
				IgnoreIncomplete: true,
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := installedDirsNotIgnored(tc.rep)
			if !tc.want {
				wantNone(t, got)
				return
			}
			// No fix: editing .gitignore is a file edit.
			wantOne(t, got, "GIT-002", SeverityWarning, "")
			if !strings.Contains(got[0].Evidence, tc.wantTxt) {
				t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, tc.wantTxt)
			}
		})
	}
}

// TestInstalledDirsGroupsNames reports every uncovered directory in one
// finding instead of repeating the rule per directory.
func TestInstalledDirsGroupsNames(t *testing.T) {
	got := installedDirsNotIgnored(gitRepo([]string{"node_modules", ".venv"}, "src"))
	wantOne(t, got, "GIT-002", SeverityWarning, "")
	for _, name := range []string{"node_modules", ".venv"} {
		if !strings.Contains(got[0].Evidence, name) {
			t.Errorf("Evidence = %q, want it to mention %q", got[0].Evidence, name)
		}
	}
}
