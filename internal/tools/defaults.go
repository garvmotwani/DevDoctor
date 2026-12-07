package tools

import "runtime"

// Defaults returns every tool DevDoctor knows how to check in Phase 2.
// This list is policy, not mechanism: adding a tool is one entry here
// and no changes anywhere else. It is a catalogue, not a checklist —
// the caller selects the tools the scanned project actually requires.
func Defaults() []Tool {
	return []Tool{
		{
			Name:           "Git",
			Command:        "git",
			VersionArgs:    []string{"--version"},
			VersionPattern: `git version (\S+)`,
		},
		{
			Name:           "Node.js",
			Command:        "node",
			VersionArgs:    []string{"--version"},
			VersionPattern: `v?(\d[\w.+-]*)`,
		},
		{
			Name:           "npm",
			Command:        "npm",
			VersionArgs:    []string{"--version"},
			VersionPattern: `(\d[\w.+-]*)`,
		},
		pythonTool(),
		{
			Name:           "Go",
			Command:        "go",
			VersionArgs:    []string{"version"},
			VersionPattern: `go version go(\S+)`,
		},
		{
			Name:           "pip",
			Command:        "pip",
			VersionArgs:    []string{"--version"},
			VersionPattern: `pip (\d[\w.+-]*)`,
		},
		{
			Name:           "Docker",
			Command:        "docker",
			VersionArgs:    []string{"--version"},
			VersionPattern: `Docker version (\d[\d.]*)`,
		},
	}
}

// pythonTool is the Python check for the running platform.
func pythonTool() Tool {
	return pythonToolFor(runtime.GOOS)
}

// pythonToolFor builds the Python check for one platform, so the selection is
// testable without running a real interpreter.
//
// On Windows, "python" can resolve to the Microsoft Store alias, which exits
// with an error instead of starting an interpreter, while the Python Launcher
// ("py -3") reaches the real installation. Making the launcher a fallback means
// a working Python is no longer reported as missing when the conventional name
// is the placeholder. Elsewhere the conventional command is the whole list,
// exactly as before.
func pythonToolFor(goos string) Tool {
	tool := Tool{
		Name:           "Python",
		Command:        "python",
		VersionArgs:    []string{"--version"},
		VersionPattern: `Python (\d[\w.+-]*)`,
	}
	if goos == "windows" {
		tool.Fallbacks = []Invocation{
			{Command: "py", VersionArgs: []string{"-3", "--version"}},
			{Command: "python3", VersionArgs: []string{"--version"}},
		}
	}
	return tool
}
