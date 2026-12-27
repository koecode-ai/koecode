// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// npm's shims are resolved by the bin of the package that declares them;
// a batch or PowerShell file alone is not started.
func TestLaunchRule(t *testing.T) {
	prefix, nodeDir := t.TempDir(), t.TempDir()
	node := filepath.Join(nodeDir, "node.exe")
	write(t, node, "")
	modules := filepath.Join(prefix, "node_modules")
	for _, name := range []string{"codex", "opencode", "lone", "escape"} {
		write(t, filepath.Join(prefix, name), "#!/bin/sh\n")
		write(t, filepath.Join(prefix, name+".cmd"), "@ECHO off\r\n")
		write(t, filepath.Join(prefix, name+".ps1"), "")
	}
	write(t, filepath.Join(modules, "@openai", "codex", "package.json"), `{"name":"@openai/codex","bin":{"codex":"bin/codex.js"}}`)
	write(t, filepath.Join(modules, "opencode-ai", "package.json"), `{"name":"opencode-ai","bin":{"opencode":"bin/opencode.exe"}}`)
	write(t, filepath.Join(modules, "escape", "package.json"), `{"name":"escape","bin":{"escape":"../../evil.exe"}}`)
	write(t, filepath.Join(prefix, "grok.cmd"), "")
	write(t, filepath.Join(modules, "grok", "package.json"), `{"name":"grok","bin":"grok.exe"}`)
	write(t, filepath.Join(prefix, "tool.bat"), "")
	write(t, filepath.Join(prefix, "real.exe"), "")
	env := []string{"PATH=" + nodeDir}

	cases := []struct {
		file    string
		program string
		prefix  []string
	}{
		{"codex.cmd", node, []string{filepath.Join(modules, "@openai", "codex", "bin", "codex.js")}},
		{"opencode.cmd", filepath.Join(modules, "opencode-ai", "bin", "opencode.exe"), nil},
		{"grok.cmd", filepath.Join(modules, "grok", "grok.exe"), nil},
		{"real.exe", filepath.Join(prefix, "real.exe"), nil},
		{"lone.cmd", "", nil},
		{"escape.cmd", "", nil},
		{"tool.bat", "", nil},
		{"codex.ps1", "", nil},
	}
	for _, c := range cases {
		program, args, err := launch(filepath.Join(prefix, c.file), env)
		if c.program == "" {
			if !errors.Is(err, ErrNotProgram) {
				t.Errorf("%s: err = %v, want ErrNotProgram", c.file, err)
			}
			continue
		}
		if err != nil || program != c.program || !slices.Equal(args, c.prefix) {
			t.Errorf("%s: %q %q %v; want %q %q", c.file, program, args, err, c.program, c.prefix)
		}
	}
	// Without node, the CLI is installed and cannot run: found, and its
	// start fails saying node is missing.
	noNode := []string{"PATH=" + prefix}
	if _, _, err := launch(filepath.Join(prefix, "codex.cmd"), noNode); !errors.Is(err, ErrNotProgram) || !errors.Is(err, errNoNode) {
		t.Errorf("a JavaScript shim without node: err = %v", err)
	}
	if got := findProgram("codex", prefix, noNode); !strings.EqualFold(got, filepath.Join(prefix, "codex.cmd")) {
		t.Errorf("findProgram(codex) without node = %q, want the shim", got)
	}
	if err := prepareSpec(&Spec{Path: "codex", Env: noNode}); !errors.Is(err, errNoNode) || !strings.Contains(err.Error(), "node is not on PATH") {
		t.Errorf("prepareSpec without node: %v", err)
	}
	if got := findProgram("codex", prefix, env); !strings.EqualFold(got, filepath.Join(prefix, "codex.cmd")) {
		t.Errorf("findProgram(codex) = %q", got)
	}
	if got := findProgram("tool", prefix, env); got != "" {
		t.Errorf("findProgram(tool) = %q, a batch file", got)
	}
	spec := Spec{Path: "codex", Args: []string{"app-server"}, Env: []string{"PATH=" + prefix + ";" + nodeDir}}
	if err := prepareSpec(&spec); err != nil || spec.Path != node || !slices.Equal(spec.Args, []string{cases[0].prefix[0], "app-server"}) {
		t.Errorf("prepareSpec = %+v, %v", spec, err)
	}
}
