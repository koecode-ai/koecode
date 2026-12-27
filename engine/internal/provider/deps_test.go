// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider_test

import (
	"go/ast"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/gosrc"
)

const moduleRoot = "../.."

// shared are the folders of internal/provider that are not an agent's:
// every other folder right under it is an agent's package.
var shared = map[string]bool{"agentkit": true, "agenttext": true, "builtin": true, "printrun": true, "providertest": true, "tuihooks": true}

// agentDirs are the agents' folders, relative to the module.
func agentDirs(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(moduleRoot, "internal", "provider"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !shared[e.Name()] {
			out = append(out, "internal/provider/"+e.Name())
		}
	}
	if len(out) < 3 {
		t.Fatalf("agent folders %v: is the module root right?", out)
	}
	return out
}

// mayImport tells whether production package pkg may import the agent of
// folder dir: only the composition root (builtin), the agent watch
// (tools/agentwatch, which compares what each agent pins with what it
// publishes) and the agent's test doubles, internal/testutil/fake<agent>/...
// (fakeclaude for claudecode).
func mayImport(pkg, dir string) bool {
	if pkg == gosrc.Module+"/internal/provider/builtin" || pkg == gosrc.Module+"/tools/agentwatch" {
		return true
	}
	rel, ok := strings.CutPrefix(pkg, gosrc.Module+"/internal/testutil/")
	if !ok {
		return false
	}
	name, ok := strings.CutPrefix(strings.SplitN(rel, "/", 2)[0], "fake")
	return ok && name != "" && strings.HasPrefix(path.Base(dir), name)
}

// TestNothingOutsideAnAgentImportsIt: no production package outside an
// agent's folder imports it, but builtin and the agent's test doubles.
func TestNothingOutsideAnAgentImportsIt(t *testing.T) {
	for _, dir := range agentDirs(t) {
		t.Run(path.Base(dir), func(t *testing.T) {
			pkg := gosrc.Module + "/" + dir
			skip := func(rel string) bool { return gosrc.Under(rel, dir) }
			gosrc.Walk(t, moduleRoot, 10, skip, func(f gosrc.File) {
				if f.Test || mayImport(f.Pkg, dir) {
					return
				}
				for _, p := range gosrc.Imports(f) {
					if gosrc.Under(p, pkg) {
						t.Errorf("%s imports %s", f.Rel, p)
					}
				}
			})
		})
	}
}

// TestDomainAndSessionsDoNotImportBuiltin: the plans, the other domain
// services and the sessions reach the agents through the common interface
// only; the engine's start hands them what builtin made.
func TestDomainAndSessionsDoNotImportBuiltin(t *testing.T) {
	builtin := gosrc.Module + "/internal/provider/builtin"
	gosrc.Walk(t, moduleRoot, 10, nil, func(f gosrc.File) {
		if f.Test || !(gosrc.Under(f.Rel, "internal/domain") || gosrc.Under(f.Rel, "internal/session")) {
			return
		}
		for _, p := range gosrc.Imports(f) {
			if gosrc.Under(p, builtin) {
				t.Errorf("%s imports %s", f.Rel, p)
			}
		}
	})
}

// agentMarkers are the string literals only one agent's code has any
// reason to contain.
type agentMarkers struct {
	name    string
	dir     string // the agent's folder, relative to the module
	markers []string
	// core are the shared folders that may hold the markers in
	// coreMarkers: the hook schema the agent set and other agents follow.
	core        []string
	coreMarkers []string
	// followers are the folders of agents that follow its schema and
	// options, each with the markers it shares.
	followers map[string][]string
}

var markers = []agentMarkers{{
	name: "Claude Code",
	dir:  "internal/provider/claudecode",
	markers: []string{
		".claude/",
		"hook_event_name",
		"--session-id",
		"--resume",
		"--append-system-prompt",
		"--settings",
		"UserPromptSubmit",
		"PreToolUse",
		"<pasted_content",
	},
	// The core of the agents that run their own terminal and report through
	// hooks reads the hook body and the shared hook names, which Claude
	// Code's schema set, and so do the helpers of its tests, which post
	// hook bodies.
	core:        []string{"internal/provider/tuihooks", "internal/testutil/hooktest"},
	coreMarkers: []string{"hook_event_name", "UserPromptSubmit", "PreToolUse"},
	// Shared hook names and CLI options, enumerated per provider.
	followers: map[string][]string{
		"internal/provider/antigravity": {"UserPromptSubmit", "PreToolUse", "--settings"},
		"internal/provider/copilot":     {"UserPromptSubmit", "PreToolUse", "--session-id", "--resume"},
		"internal/provider/qwen":        {"UserPromptSubmit", "PreToolUse", "--session-id", "--resume", "--append-system-prompt"},
		"internal/testutil/fakeqwen":    {"--session-id", "--resume", "--append-system-prompt"},
	},
}, {
	name:    "Antigravity",
	dir:     "internal/provider/antigravity",
	markers: []string{"AGY_CLI_OSC7501", "--conversation", "--no-server"},
}, {
	name:    "Copilot",
	dir:     "internal/provider/copilot",
	markers: []string{"--no-auto-update", "--no-ask-user"},
}, {
	// Its settings' variables, its options and its input file's answer.
	// The core reads its dual output (stream-json) and writes its input
	// file with the command names the profile gives it.
	name: "Qwen Code",
	dir:  "internal/provider/qwen",
	markers: []string{
		"QWEN_CODE_SYSTEM_DEFAULTS_PATH",
		"QWEN_CODE_SYSTEM_SETTINGS_PATH",
		"confirmation_response",
		"--json-file",
		"--input-file",
		"--approval-mode",
		"--exclude-tools",
		"--allowed-tools",
	},
}, {
	// Its server's variables, routes and SSE event names.
	name: "OpenCode",
	dir:  "internal/provider/opencode",
	markers: []string{
		"OPENCODE_PASSWORD",
		"OPENCODE_CONFIG",
		"/api/session",
		"/api/event",
		"permission.asked",
		"form.created",
		"session.execution.",
		"session.text.delta",
	},
}, {
	// Its app-server's JSON-RPC methods, fields and variables.
	name: "Codex",
	dir:  "internal/provider/codex",
	markers: []string{
		"CODEX_HOME",
		"app-server",
		"thread/start",
		"thread/resume",
		"turn/start",
		"turn/steer",
		"turn/interrupt",
		"requestApproval",
		"serverRequest/resolved",
		"developerInstructions",
		"clientUserMessageId",
	},
}}

// follows tells whether the file rel is of an agent that follows pr and
// shares marker m.
func (pr agentMarkers) follows(rel, m string) bool {
	for dir, shared := range pr.followers {
		if gosrc.Under(rel, dir) && slices.Contains(shared, m) {
			return true
		}
	}
	return false
}

// TestNoAgentLiteralsOutsideIt: no production package outside an agent's
// folder carries its own literals, but those that may import it.
func TestNoAgentLiteralsOutsideIt(t *testing.T) {
	for _, pr := range markers {
		t.Run(pr.name, func(t *testing.T) {
			skip := func(rel string) bool { return gosrc.Under(rel, pr.dir) }
			gosrc.Walk(t, moduleRoot, 10, skip, func(f gosrc.File) {
				if f.Test || mayImport(f.Pkg, pr.dir) {
					return
				}
				ast.Inspect(f.AST, func(n ast.Node) bool {
					lit, ok := n.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						return true
					}
					for _, m := range pr.markers {
						if slices.ContainsFunc(pr.core, func(dir string) bool { return gosrc.Under(f.Rel, dir) }) && slices.Contains(pr.coreMarkers, m) {
							continue
						}
						if pr.follows(f.Rel, m) {
							continue
						}
						if strings.Contains(lit.Value, m) {
							t.Errorf("%s: %s literal %q in %s", f.Fset.Position(lit.Pos()), pr.name, m, f.Rel)
						}
					}
					return true
				})
			})
		})
	}
}
