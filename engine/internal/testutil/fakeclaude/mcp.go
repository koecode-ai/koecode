// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//lint:file-ignore ST1005 the error texts copy the real CLI's messages, capitals included.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"koecode.ai/engine/internal/testguard"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakekit"
)

// runMCP is `claude mcp add-json` and `claude mcp remove` as CLI 2.1.311
// does them: scope user in mcpServers of
// ~/.claude.json, local in projects[<key>].mcpServers (key: the git root
// that holds the working directory, or the directory, symlinks resolved),
// project in the working directory's .mcp.json. add-json refuses a name the
// scope has; remove of a missing name exits 1 with "No MCP server named".
// Each call is appended to $FAKECLAUDE_MCP_CALLS; $FAKECLAUDE_MCP_FAIL makes
// it fail with that text. Like the CLI, it rewrites the whole file.
func runMCP(args []string) int {
	dir, _ := os.Getwd()
	home := os.Getenv("HOME")
	if path := os.Getenv(script.EnvMCPCalls); path != "" {
		_ = fakekit.AppendJSON(path, script.MCPCall{Args: append([]string{"mcp"}, args...), Dir: dir, Home: home})
	}
	if msg := os.Getenv(script.EnvMCPFail); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		return 1
	}
	if err := mcpCommand(args, dir, home); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func mcpCommand(args []string, dir, home string) error {
	if len(args) == 0 {
		return errors.New("Usage: claude mcp <command>")
	}
	sub, rest := args[0], args[1:]
	scope := "local"
	var positional []string
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "-s", "--scope":
			if i+1 >= len(rest) {
				return errors.New("error: option '-s, --scope <scope>' argument missing")
			}
			i++
			scope = rest[i]
		default:
			positional = append(positional, rest[i])
		}
	}
	if scope != "local" && scope != "user" && scope != "project" {
		return fmt.Errorf("Invalid scope: %s. Must be one of: local, user, project", scope)
	}
	file, path := filepath.Join(home, ".claude.json"), []string{"mcpServers"}
	switch scope {
	case "local":
		path = []string{"projects", configKey(dir), "mcpServers"}
	case "project":
		file = filepath.Join(dir, ".mcp.json")
	}
	doc, err := readObject(file)
	if err != nil {
		return err
	}
	servers := objectAt(doc, path)
	switch sub {
	case "add-json":
		if len(positional) != 2 {
			return errors.New("Usage: claude mcp add-json [options] <name> <json>")
		}
		name := positional[0]
		var def map[string]any
		if err := json.Unmarshal([]byte(positional[1]), &def); err != nil {
			return fmt.Errorf("Invalid JSON: %v", err)
		}
		if _, ok := servers[name]; ok {
			return fmt.Errorf("MCP server %s already exists in %s config", name, scope)
		}
		servers[name] = def
	case "remove":
		if len(positional) != 1 {
			return errors.New("Usage: claude mcp remove [options] <name>")
		}
		name := positional[0]
		if _, ok := servers[name]; !ok {
			return fmt.Errorf("No MCP server named %s found in %s config", name, scope)
		}
		delete(servers, name)
	default:
		return fmt.Errorf("error: unknown command '%s'", sub)
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	testguard.Write(file)
	return os.WriteFile(file, append(data, '\n'), 0o600)
}

func readObject(file string) (map[string]any, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %v", file, err)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return doc, nil
}

// objectAt is the object at path, created when missing.
func objectAt(doc map[string]any, path []string) map[string]any {
	cur := doc
	for _, key := range path {
		next, ok := cur[key].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[key] = next
		}
		cur = next
	}
	return cur
}

// configKey is dir's entry in projects as the CLI spells it: the root of
// its git repository, or dir, links resolved, with forward slashes (the
// CLI's spelling on Windows).
func configKey(dir string) string {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		resolved = dir
	}
	for d := resolved; ; {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return filepath.ToSlash(d)
		}
		parent := filepath.Dir(d)
		if parent == d {
			return filepath.ToSlash(resolved)
		}
		d = parent
	}
}
