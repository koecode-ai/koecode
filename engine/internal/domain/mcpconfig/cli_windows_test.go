// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// Claude Code installed by npm is claude.cmd, its shim: `claude mcp
// add-json` runs the program it stands for, never cmd.exe, so a
// definition whose URL holds & (cmd.exe's second command) and a header
// with %PATH% and quotes reaches the CLI as it is, and nothing else runs.
func TestCLIAddThroughNPMShim(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	shim := fakecli.WriteNPM(t, t.TempDir(), "claude", fakecli.Spec{Args: argsFile})
	cli := &CLI{Executable: shim, Home: t.TempDir()}
	def := koewire.McpServerDefinition{
		Type:    koewire.McpTransportHTTP,
		URL:     ptr("https://x.example/mcp?a=1&echo INJECTED&b=2"),
		Headers: map[string]string{"Authorization": `Bearer %PATH% ^ "q"`},
	}
	data, err := DefinitionJSON(def)
	if err != nil {
		t.Fatal(err)
	}
	if err := cli.Add(context.Background(), "srv", def, koewire.McpServerOriginUser, t.TempDir()); err != nil {
		t.Fatalf("add: %v", err)
	}
	got, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"mcp", "add-json", "-s", "user", "srv", string(data)}
	if args := strings.Split(strings.TrimSuffix(string(got), "\n"), "\n"); !slices.Equal(args, want) {
		t.Fatalf("arguments %q, want %q", args, want)
	}
	if removed, err := cli.Remove(context.Background(), "srv", koewire.McpServerOriginUser, t.TempDir()); err != nil || !removed {
		t.Fatalf("remove: %v, %v", removed, err)
	}
	if _, err := os.Stat(fakecli.NPMShimMark(shim)); !os.IsNotExist(err) {
		t.Fatalf("cmd.exe ran the shim (%v)", err)
	}
}

// Claude Code as npm installs it is a JavaScript file that node runs:
// `claude mcp add-json` on its shim, given by its path (so no login PATH
// was found with it), runs node with it, the node beside the shim first,
// and the CLI gets the one PATH of the user's environment (term.CLIEnv),
// never a second one with folders of Unix that hides the system's.
func TestCLIAddThroughNPMScript(t *testing.T) {
	prefix := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "args")
	envFile := filepath.Join(t.TempDir(), "env")
	shim := fakecli.WriteNPMScript(t, prefix, "claude", fakecli.Spec{Args: argsFile, Env: envFile})
	fakecli.WriteNode(t, prefix)
	cli := &CLI{Executable: shim, Home: t.TempDir()}
	def := koewire.McpServerDefinition{Type: koewire.McpTransportHTTP, URL: ptr("https://x.example/mcp")}
	data, err := DefinitionJSON(def)
	if err != nil {
		t.Fatal(err)
	}
	if err := cli.Add(context.Background(), "srv", def, koewire.McpServerOriginUser, t.TempDir()); err != nil {
		t.Fatalf("add: %v", err)
	}
	got, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if args, want := strings.Split(strings.TrimSuffix(string(got), "\n"), "\n"), []string{"mcp", "add-json", "-s", "user", "srv", string(data)}; !slices.Equal(args, want) {
		t.Fatalf("arguments %q, want %q", args, want)
	}
	env, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, kv := range strings.Split(string(env), "\n") {
		if name, value, _ := strings.Cut(kv, "="); strings.EqualFold(name, "PATH") {
			paths = append(paths, value)
		}
	}
	if len(paths) != 1 {
		t.Fatalf("the CLI got %d PATH variables, want 1: %q", len(paths), paths)
	}
	dirs := strings.Split(paths[0], string(os.PathListSeparator))
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if !strings.EqualFold(dirs[0], prefix) || !slices.ContainsFunc(dirs, func(d string) bool { return strings.EqualFold(filepath.Clean(d), system) }) {
		t.Fatalf("the CLI's PATH is %q, want the shim's folder first and %s on it", paths[0], system)
	}
	if slices.ContainsFunc(dirs, func(d string) bool { return strings.HasPrefix(d, "/") }) {
		t.Fatalf("the CLI's PATH has folders of Unix: %q", paths[0])
	}
	if _, err := os.Stat(fakecli.NPMShimMark(shim)); !os.IsNotExist(err) {
		t.Fatalf("cmd.exe ran the shim (%v)", err)
	}
}
