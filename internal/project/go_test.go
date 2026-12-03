package project

import (
	"strings"
	"testing"
)

// TestScanGoModule covers the two directives DevDoctor keeps and, just as
// importantly, the ones it drops.
func TestScanGoModule(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/go.mod": `// module comment
module github.com/example/demo // trailing comment

go 1.22

require (
	github.com/x/y v1.2.3
)

replace github.com/x/y => ../local
`,
		"fakeDir/main.go":       "package main\n",
		"fakeDir/internal/a.go": "package a\n",
	})

	wantLabels(t, rep, []string{
		"Go project",
		"Go module | github.com/example/demo",
		"Go version | 1.22",
	}, []string{"Node.js project", "plain directory"})

	if rep.GoModule == nil {
		t.Fatal("expected a parsed Go module")
	}
	if rep.GoModule.Module != "github.com/example/demo" {
		t.Errorf("Module = %q", rep.GoModule.Module)
	}
	if rep.GoModule.Version != "1.22" {
		t.Errorf("Version = %q", rep.GoModule.Version)
	}
	// Only top-level .go files are counted; nested packages are not walked.
	if rep.GoFiles != 1 {
		t.Errorf("GoFiles = %d, want 1", rep.GoFiles)
	}
	// A requirement is reduced to a yes/no answer; the module path and
	// version of the requirement itself never reach the report.
	if !rep.GoModule.Requires {
		t.Error("Requires = false, want true for a require block")
	}
	dump := strings.ToLower(rep.GoModule.Module + " " + rep.GoModule.Version)
	if strings.Contains(dump, "require") || strings.Contains(dump, "replace") || strings.Contains(dump, "v1.2.3") {
		t.Errorf("go.mod details leaked into the report: %s", dump)
	}
}

// TestScanGoFilesWithoutModule is the GO-002 evidence: loose source files are
// counted even though the directory has no recognizable project marker.
func TestScanGoFilesWithoutModule(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/main.go":     "package main\n",
		"fakeDir/scratch.go":  "package main\n",
		"fakeDir/notes.txt":   "not Go\n",
		"fakeDir/sub/deep.go": "package sub\n",
	})
	if rep.GoModule != nil {
		t.Errorf("GoModule = %+v, want nil", rep.GoModule)
	}
	if rep.GoFiles != 2 {
		t.Errorf("GoFiles = %d, want 2", rep.GoFiles)
	}
	wantLabels(t, rep, []string{"plain directory"}, []string{"Go project"})
}

// TestScanGoModuleWithoutDirectives keeps a present-but-minimal go.mod from
// being treated as absent evidence.
// TestScanGoRequires covers the three shapes a requirement takes and the two
// cases that declare none.
func TestScanGoRequires(t *testing.T) {
	cases := []struct {
		name string
		mod  string
		want bool
	}{
		{"block", "module m\n\nrequire (\n\tgithub.com/x/y v1.2.3\n)\n", true},
		{"single line", "module m\n\nrequire github.com/x/y v1.2.3\n", true},
		{"indirect inside a block", "module m\n\nrequire (\n\tgithub.com/x/y v1.2.3 // indirect\n)\n", true},
		{"empty block", "module m\n\nrequire (\n)\n", false},
		{"no requirements", "module m\n\ngo 1.22\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := scan(t, map[string]string{"fakeDir/go.mod": tc.mod})
			if rep.GoModule == nil {
				t.Fatal("expected a parsed Go module")
			}
			if rep.GoModule.Requires != tc.want {
				t.Errorf("Requires = %v, want %v", rep.GoModule.Requires, tc.want)
			}
		})
	}
}

func TestScanGoModuleWithoutDirectives(t *testing.T) {
	rep := scan(t, map[string]string{
		"fakeDir/go.mod": "// nothing declared yet\n",
	})
	if rep.GoModule == nil {
		t.Fatal("expected GoModule for a present go.mod")
	}
	if rep.GoModule.Module != "" || rep.GoModule.Version != "" {
		t.Errorf("GoModule = %+v, want empty directives", rep.GoModule)
	}
	wantLabels(t, rep, []string{"Go project"}, []string{"Go module |", "Go version |"})
}

func TestScanGoManifestFactsAreDeterministic(t *testing.T) {
	files := map[string]string{
		"fakeDir/go.mod":  "module example.com/demo\n\ngo 1.23.4\n",
		"fakeDir/main.go": "package main\n",
	}
	first := scan(t, files)
	second := scan(t, files)
	if first.GoModule == nil || second.GoModule == nil || *first.GoModule != *second.GoModule {
		t.Errorf("GoModule differs between scans: %+v / %+v", first.GoModule, second.GoModule)
	}
}
