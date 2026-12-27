// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package scriptedmodel is the scripted model (testutil/scriptedmodel) for
// the real ACP agents the recorder runs (fakeacp/recordings): for each, the
// wire it speaks, the names of its tools and how it is pointed at the
// model, with no account, no key of a provider and no network.
//
//   - Gemini CLI speaks Gemini's GenerateContent to GOOGLE_GEMINI_BASE_URL
//     (documented; plain HTTP is allowed for localhost) with any
//     GEMINI_API_KEY. Its settings turn off the usage statistics and the
//     telemetry, fix the model, so it calls no model router, and turn off
//     its folder trust: in a folder it does not trust (all of them, with
//     folder trust on, its default) it starts no MCP server, the engine's
//     included.
//   - GitHub Copilot CLI speaks Chat Completions to the provider of its
//     COPILOT_PROVIDER_* variables (bring your own key, documented in
//     `copilot help environment`), with COPILOT_OFFLINE so it signs in to
//     nothing.
//   - Grok Build speaks Chat Completions to the model of its config.toml
//     ([model.<name>] base_url), with its remote fetches, telemetry and
//     updates off, and a permission rule that asks for `touch`, which it
//     would otherwise run without asking.
//
// Markers (in the prompt), besides the shared [text], [slow] and [fail]:
//
//	[run]       runs `touch koe-marker.txt` with the agent's shell tool
//	[mcp]       calls list_tasks of the engine's MCP server (koecode)
//	[question]  asks the user (Grok's ask_user_question; the other
//	            agents have no tool to ask)
//
// After a tool's output it answers "Done.".
package scriptedmodel

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
)

// Name is the model's name in each agent's settings.
const Name = "scripted"

// Command is what [run] runs.
const Command = "touch koe-marker.txt"

// Agent is one ACP agent of the engine's catalogue, pointed at the scripted
// model.
type Agent struct {
	// ID is its id in the catalogue.
	ID   string
	wire sm.Wire
	// shell is its shell tool's call of cmd.
	shell func(cmd string) sm.Call
	// mcp is its call of list_tasks of the koecode MCP server.
	mcp sm.Call
	// question is its call that asks the user; nil when it has none.
	question *sm.Call
	// titleTool is the only tool of its request for the session's title,
	// which gets a title ("" when it makes none).
	titleTool string
	// setup writes its settings in home and gives its environment, for
	// the model at base (ending in /v1).
	setup func(home, base string) ([]string, error)
}

// Agents are the ACP agents recorded, in the catalogue's order.
var Agents = []Agent{
	{
		ID: "gemini", wire: sm.GenerateContent,
		shell: func(cmd string) sm.Call {
			return sm.Call{Name: "run_shell_command", Args: map[string]any{"command": cmd, "description": "Create the marker file."}}
		},
		mcp: sm.Call{Name: "mcp_koecode_list_tasks", Args: map[string]any{}},
		setup: func(home, base string) ([]string, error) {
			err := writeFile(filepath.Join(home, ".gemini", "settings.json"),
				`{"privacy":{"usageStatisticsEnabled":false},"telemetry":{"enabled":false},"model":{"name":"gemini-2.5-flash"},"security":{"folderTrust":{"enabled":false}}}`)
			return []string{"GEMINI_API_KEY=scripted", "GOOGLE_GEMINI_BASE_URL=" + strings.TrimSuffix(base, "/v1")}, err
		},
	},
	{
		ID: "copilot", wire: sm.ChatCompletions,
		shell: func(cmd string) sm.Call {
			return sm.Call{Name: "bash", Args: map[string]any{"command": cmd, "description": "Create the marker file."}}
		},
		mcp: sm.Call{Name: "koecode-list_tasks", Args: map[string]any{}},
		setup: func(_, base string) ([]string, error) {
			return []string{"COPILOT_OFFLINE=true", "COPILOT_AUTO_UPDATE=false", "COPILOT_PROVIDER_TYPE=openai",
				"COPILOT_PROVIDER_BASE_URL=" + base, "COPILOT_PROVIDER_API_KEY=scripted", "COPILOT_MODEL=" + Name}, nil
		},
	},
	{
		ID: "grok", wire: sm.ChatCompletions,
		shell: func(cmd string) sm.Call {
			return sm.Call{Name: "run_terminal_command", Args: map[string]any{"command": cmd, "description": "Create the marker file."}}
		},
		// Grok defers the MCP servers' tools: use_tool runs one by name.
		mcp:       sm.Call{Name: "use_tool", Args: map[string]any{"tool_name": "koecode__list_tasks", "tool_input": map[string]any{}}},
		titleTool: "session_title",
		question: &sm.Call{Name: "ask_user_question", Args: map[string]any{"questions": []any{map[string]any{
			"question": "Which color?", "header": "Color", "multiSelect": false,
			"options": []any{map[string]any{"label": "Red", "description": "Warm."}, map[string]any{"label": "Blue", "description": "Cold."}},
		}}}},
		setup: func(home, base string) ([]string, error) {
			err := writeFile(filepath.Join(home, ".grok", "config.toml"), `[models]
default = "`+Name+`"

[model.`+Name+`]
model = "`+Name+`"
base_url = "`+base+`"
name = "Scripted"
api_key = "scripted"

[features]
remote_fetch = false
telemetry = false

[cli]
auto_update = false

# Grok runs the commands it deems safe (touch among them) without asking;
# this rule of the user's makes it ask for Command.
[permission]
rules = [
  { action = "ask", tool = "bash", pattern = "touch *" },
]
`)
			return []string{"GROK_DISABLE_AUTOUPDATER=1"}, err
		},
	},
}

// Find is the agent of id.
func Find(id string) (Agent, bool) {
	for _, a := range Agents {
		if a.ID == id {
			return a, true
		}
	}
	return Agent{}, false
}

// Asks reports whether the agent has a tool to ask the user.
func (a Agent) Asks() bool { return a.question != nil }

// New serves the model for a until the test ends and sets a up in home:
// its settings there, and the variables its environment needs.
func (a Agent) New(t testing.TB, home string) (*sm.Model, []string) {
	t.Helper()
	m, base := sm.New(t, a.wire, a.script())
	env, err := a.setup(home, base)
	if err != nil {
		t.Fatal(err)
	}
	return m, env
}

func (a Agent) script() sm.Script {
	markers := []sm.Marker{
		sm.Fixed("[run]", sm.Calls(a.shell(Command))),
		sm.Fixed("[mcp]", sm.Calls(a.mcp)),
	}
	if a.question != nil {
		markers = append(markers, sm.Fixed("[question]", sm.Calls(*a.question)))
	}
	s := sm.Script{Default: "Scripted answer.", Markers: markers}
	if a.titleTool != "" {
		s.Title, s.TitleTool = "Scripted session", a.titleTool
	}
	return s
}

// Isolate keeps the developer's agent settings and credentials out of the
// agents' environment: every variable of these agents, of their model
// providers and of proxies is unset for the test.
func Isolate(t *testing.T) {
	prefixes := []string{"GEMINI_", "GOOGLE_", "COPILOT_", "GH_", "GITHUB_", "XAI_", "GROK_", "OPENAI_", "ANTHROPIC_"}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		if strings.HasSuffix(upper, "_PROXY") || slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(upper, p) }) {
			t.Setenv(name, "")
			_ = os.Unsetenv(name)
		}
	}
}

// Binary is the agent's CLI: $KOECODE_<ID>_BIN, or its command on the
// PATH.
func (a Agent) Binary(t testing.TB) string {
	t.Helper()
	if bin := os.Getenv("KOECODE_" + strings.ToUpper(a.ID) + "_BIN"); bin != "" {
		return bin
	}
	bin, err := exec.LookPath(a.ID)
	if err != nil {
		t.Fatalf("no %s: set KOECODE_%s_BIN", a.ID, strings.ToUpper(a.ID))
	}
	return bin
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o600)
}
