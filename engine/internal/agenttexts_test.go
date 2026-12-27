// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// claudeMD is the name no text for an agent may carry.
const claudeMD = "CLAUDE" + ".md"

// claudeMDAllowed are where the engine may name it: Claude Code's own
// provider (its sessions read it), the constants of the default agent's
// file (provider.DefaultAgentInstructionFile) and of Koe's memory
// (session.KoeMemoryFile), and the line of Koe's prompt about its
// memory.
var claudeMDAllowed = []struct{ path, has string }{
	{"provider/claudecode/", ""},
	{"provider/agent.go", "DefaultAgentInstructionFile = "},
	{"session/koe.go", "KoeMemoryFile = "},
	{"session/orchestrator_prompt.txt", "{{MEMORY_PATH}}"},
}

func claudeMDAllowedAt(path, line string) bool {
	for _, a := range claudeMDAllowed {
		if strings.HasPrefix(path, a.path) && strings.Contains(line, a.has) {
			return true
		}
	}
	return false
}

// TestNoClaudeMDInAgentTexts: no text the engine sends an
// agent names CLAUDE.md: every string literal of the engine's Go code and
// every text it embeds (prompts, the MCP catalogue) outside claudeMDAllowed.
// A text names its agent's file (AgentInfo.Instructions()) or, when common
// to every agent, the neutral «instruction file for agents». Comments,
// tests and test data are not texts for agents.
func TestNoClaudeMDInAgentTexts(t *testing.T) {
	var found []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" || d.Name() == "testutil" {
				return filepath.SkipDir
			}
			return nil
		}
		path = filepath.ToSlash(path)
		switch ext := filepath.Ext(path); {
		case strings.HasSuffix(path, "_test.go"):
		case ext == ".go":
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			lines := strings.Split(string(src), "\n")
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING || !strings.Contains(lit.Value, claudeMD) {
					return true
				}
				line := fset.Position(lit.Pos()).Line
				if !claudeMDAllowedAt(path, lines[line-1]) {
					found = append(found, path+":"+lines[line-1])
				}
				return true
			})
		case ext == ".txt" || ext == ".json" || ext == ".md" || ext == ".yaml":
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(src), "\n") {
				if strings.Contains(line, claudeMD) && !claudeMDAllowedAt(path, line) {
					found = append(found, path+":"+strconv.Itoa(i+1)+": "+line)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		t.Errorf("%s names it in a text for agents: %s", claudeMD, f)
	}
}
