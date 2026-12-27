// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package scriptedmodel is the scripted model (testutil/scriptedmodel) for
// the real Qwen Code CLI the recorder runs (fakeqwen/recordings): its
// wire, the names of its tools and how it is pointed at the model, with no
// account, no key of a provider and no network.
//
// Qwen Code speaks Chat Completions to a model of its `modelProviders`
// (documented in its authentication page): the settings of its home name
// one model, "scripted", whose base URL is the scripted model's, with
// `security.auth.selectedType` "openai" so it asks for no sign-in, its
// usage statistics, telemetry and updates off, no tips (they change from
// run to run), and no follow-up suggestions nor background memory agents
// (they ask the model after every turn).
//
// Markers (in the prompt), besides the shared [text], [slow], [fail] and
// [child]:
//
//	[run]       runs Command (touch koe-marker.txt) with run_shell_command
//	[mcp]       calls list_tasks of the engine's MCP server (koecode)
//	[agent]     starts a general-purpose subagent whose prompt is [run]
//	[question]  asks the user with Qwen's own ask_user_question
//
// The MCP servers' tools and the agent tool are deferred in 0.29.9: the
// model gets only their names, reviews one with tool_search and runs it
// with tool_call. [mcp] and [agent] do both, one after the other, as a
// model does. After a tool's output it answers "Done.".
package scriptedmodel

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

// Name is the model's name in the settings.
const Name = "scripted"

// KeyVar is the variable that holds the model's key, which the model does
// not check.
const KeyVar = "SCRIPTED_API_KEY"

// Tool names of Qwen Code 0.29.9 (its ToolNames; an MCP tool is
// mcp__<server>__<tool>).
const (
	ShellTool    = "run_shell_command"
	AgentTool    = "agent"
	QuestionTool = "ask_user_question"
	MCPTool      = "mcp__koecode__list_tasks"
	// SearchTool reviews a deferred tool; CallTool runs one.
	SearchTool = "tool_search"
	CallTool   = "tool_call"
)

// deferred is the round of calls that reviews the deferred tool name and
// the one that runs it with args.
func deferred(marker, name string, args map[string]any) sm.Marker {
	return sm.Steps(marker,
		sm.Calls(sm.Call{Name: SearchTool, Args: map[string]any{"query": "select:" + name}}),
		sm.Calls(sm.Call{Name: CallTool, Args: map[string]any{"name": name, "arguments": args}}))
}

// Script is how the model answers Qwen Code.
func Script() sm.Script {
	return sm.Script{Default: "Scripted answer.", Markers: []sm.Marker{
		sm.Fixed("[run]", sm.Calls(sm.Call{Name: ShellTool, Args: map[string]any{"command": Command, "description": "Create the marker file."}})),
		deferred("[mcp]", MCPTool, map[string]any{}),
		deferred("[agent]", AgentTool, map[string]any{
			"description": "Create the marker", "prompt": "[run] Create the marker file.", "subagent_type": "general-purpose",
		}),
		sm.Fixed("[question]", sm.Calls(sm.Call{Name: QuestionTool, Args: map[string]any{"questions": []any{map[string]any{
			"question": "Which color?", "header": "Color", "multiSelect": false,
			"options": []any{map[string]any{"label": "Red", "description": "Warm."}, map[string]any{"label": "Blue", "description": "Cold."}},
		}}}})),
	}}
}

// New serves the model until the test ends and writes Qwen Code's user
// settings in home for it; it returns the model, its base URL and the
// variables the CLI's environment needs.
func New(t testing.TB, home string) (*sm.Model, string, []string) {
	t.Helper()
	return NewWithScript(t, home, Script())
}

// NewWithScript uses the same isolated settings for a custom conversation.
func NewWithScript(t testing.TB, home string, script sm.Script) (*sm.Model, string, []string) {
	t.Helper()
	m, base := sm.New(t, sm.ChatCompletions, script)
	settings := map[string]any{
		"modelProviders": map[string]any{"openai": []any{map[string]any{
			"id": Name, "name": "Scripted", "baseUrl": base, "envKey": KeyVar,
		}}},
		"security":  map[string]any{"auth": map[string]any{"selectedType": "openai"}},
		"model":     map[string]any{"name": Name},
		"privacy":   map[string]any{"usageStatisticsEnabled": false},
		"telemetry": map[string]any{"enabled": false},
		"general":   map[string]any{"enableAutoUpdate": false},
		"ide":       map[string]any{"enabled": false},
		// Tips change from run to run; the feedback dialog would take
		// keys after a turn; the follow-up suggestions ask the model
		// after every turn.
		"ui": map[string]any{"hideTips": true, "enableUserFeedback": false, "enableFollowupSuggestions": false},
		// The background memory agents would ask the model after every
		// turn.
		"memory": map[string]any{"enableManagedAutoMemory": false, "enableManagedAutoDream": false},
	}
	b, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(filepath.Join(home, ".qwen", "settings.json"), b); err != nil {
		t.Fatal(err)
	}
	return m, base, []string{KeyVar + "=scripted"}
}

// Isolate keeps the developer's agent settings and credentials out of the
// CLI's environment: every variable of Qwen Code, of its model providers
// and of proxies is unset for the test.
func Isolate(t *testing.T) {
	prefixes := []string{"QWEN_", "OPENAI_", "DASHSCOPE_", "ANTHROPIC_", "GEMINI_", "GOOGLE_", "OPENROUTER_", "REQUESTY_", "BAILIAN_", "MODELSCOPE_"}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		if strings.HasSuffix(upper, "_PROXY") || slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(upper, p) }) {
			t.Setenv(name, "")
			_ = os.Unsetenv(name)
		}
	}
}

// Binary is the CLI: $KOECODE_QWEN_BIN, or qwen on the PATH.
func Binary(t testing.TB) string {
	t.Helper()
	if bin := os.Getenv("KOECODE_QWEN_BIN"); bin != "" {
		return bin
	}
	bin, err := exec.LookPath("qwen")
	if err != nil {
		t.Fatal("no qwen: set KOECODE_QWEN_BIN")
	}
	return bin
}

// WriteFile writes content to path (0600), making its folders (0700).
func WriteFile(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o600)
}
