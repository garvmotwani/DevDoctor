package project

import (
	"reflect"
	"testing"
)

func TestRequirementNames(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name:    "plain and versioned",
			content: "flask\nDjango==4.2.11\npsycopg2-binary>=2.9,<3\n",
			want:    []string{"flask", "Django", "psycopg2-binary"},
		},
		{
			name:    "extras and environment markers",
			content: "psycopg[binary,pool]>=3 ; python_version >= \"3.9\"\nuvicorn[standard]\n",
			want:    []string{"psycopg", "uvicorn"},
		},
		{
			name:    "comments, options and blank lines",
			content: "# runtime\n\n-r base.txt\n--index-url https://example.invalid/simple\n-e .\n",
			want:    nil,
		},
		{
			name:    "direct references keep the name only",
			content: "mypkg @ https://example.invalid/mypkg-1.0-py3-none-any.whl\n",
			want:    []string{"mypkg"},
		},
		{
			name:    "local paths and VCS URLs are not packages",
			content: "./local-pkg\ngit+https://example.invalid/repo.git#egg=thing\n",
			want:    nil,
		},
		{
			name:    "inline comment after a requirement",
			content: "requests  # pinned by the platform\n",
			want:    []string{"requests"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := requirementNames(tc.content); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("requirementNames() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestTomlDependencyNames(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name: "PEP 621 array on one line",
			content: `[project]
name = "demo"
dependencies = ["flask>=3", "psycopg[binary]>=3"]
`,
			want: []string{"flask", "psycopg"},
		},
		{
			name: "PEP 621 multi-line array",
			content: `[project]
requires-python = ">=3.11"
dependencies = [
  "fastapi>=0.110",
  "redis>=5",  # cache
]
`,
			want: []string{"fastapi", "redis"},
		},
		{
			name: "optional dependencies and groups",
			content: `[project.optional-dependencies]
test = ["pytest"]
[dependency-groups]
dev = ["ruff"]
`,
			want: []string{"pytest", "ruff"},
		},
		{
			name: "poetry tables",
			content: `[tool.poetry.dependencies]
python = "^3.11"
sqlalchemy = "^2.0"

[tool.poetry.group.dev.dependencies]
pytest = "^8"
`,
			want: []string{"sqlalchemy", "pytest"},
		},
		{
			name: "Pipfile packages and dev-packages",
			content: `[packages]
Django = "*"
psycopg2_binary = { version = "*", extras = ["pool"] }

[dev-packages]
pytest = "*"

[requires]
python_version = "3.11"
`,
			want: []string{"Django", "psycopg2_binary", "pytest"},
		},
		{
			name: "a project named after a client library is not a dependency",
			content: `[project]
name = "redis"
version = "0.1.0"
`,
			want: nil,
		},
		{
			// A "#" inside a quoted string is not a comment, so the line
			// still parses; the trailing comment after it is dropped.
			name:    "hash in string and trailing comment",
			content: "[project]\ndependencies = [\"pkg>=1\"]  # pinned\n",
			want:    []string{"pkg"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tomlDependencyNames(tc.content); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("tomlDependencyNames() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNormalizePythonName(t *testing.T) {
	cases := map[string]string{
		"psycopg2_binary":        "psycopg2-binary",
		"Psycopg2-Binary":        "psycopg2-binary",
		"zope.interface":         "zope-interface",
		"  mysqlclient  ":        "mysqlclient",
		"mysql-connector-python": "mysql-connector-python",
	}
	for in, want := range cases {
		if got := normalizePythonName(in); got != want {
			t.Errorf("normalizePythonName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestScanReadsPythonDependencies covers the join: every manifest is read,
// names are normalized and sorted, and the project's own name never becomes a
// dependency.
func TestScanReadsPythonDependencies(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/requirements.txt": "flask==2.3.2\npsycopg2-binary>=2.9\n-r base.txt\n",
		"fakeDir/pyproject.toml": `[project]
name = "demo-app"
dependencies = ["fastapi>=0.110"]

[tool.poetry.dependencies]
python = "^3.11"
sqlalchemy = "^2.0"
`,
		"fakeDir/Pipfile": "[packages]\nRedis = \"*\"\n",
	})

	want := []string{"fastapi", "flask", "psycopg2-binary", "redis", "sqlalchemy"}
	if !reflect.DeepEqual(rep.PythonDependencies, want) {
		t.Errorf("PythonDependencies = %v, want %v", rep.PythonDependencies, want)
	}
}

func TestScanWithoutPythonManifests(t *testing.T) {
	rep := scan(t, map[string]string{"fakeDir/go.mod": "module demo\n"})
	if len(rep.PythonDependencies) != 0 {
		t.Errorf("PythonDependencies = %v, want none", rep.PythonDependencies)
	}
}
