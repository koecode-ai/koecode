// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// The koecode MCP server goes with codemode false unless the server's
// environment sets CodeModeEnv to "1": from the engine's own or added to
// the server's (as the login shell's and the session's are); a plan agent
// keeps it false.
func TestCodeModeSwitch(t *testing.T) {
	for _, c := range []struct {
		name, env, serverEnv string
		plan                 bool
		want                 bool
	}{
		{name: "unset"},
		{name: "on", env: "1", want: true},
		{name: "on in the server's environment", serverEnv: "1", want: true},
		{name: "other value", env: "true"},
		{name: "plan agent", env: "1", plan: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv(CodeModeEnv, c.env)
			var env []string
			if c.serverEnv != "" {
				env = append(env, CodeModeEnv+"="+c.serverEnv)
			}
			r := newRig(t, env...)
			cfg := provider.SessionConfig{KoeCodeMCP: &provider.MCPServer{Command: "/bin/false"}}
			if c.plan {
				cfg.PlanAgent = &provider.PlanPolicy{Dir: r.Cwd}
			}
			s, err := r.open("S1", cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var got struct {
				MCP struct {
					Servers map[string]struct {
						CodeMode *bool `json:"codemode"`
					} `json:"servers"`
				} `json:"mcp"`
			}
			if err := json.Unmarshal(script.ReadConfig(t, r.log), &got); err != nil {
				t.Fatal(err)
			}
			k, ok := got.MCP.Servers[provider.KoeCodeMCPName]
			if !ok || k.CodeMode == nil || *k.CodeMode != c.want {
				t.Fatalf("koecode server %+v, want codemode %v", k, c.want)
			}
		})
	}
}

// A tool a Code Mode script calls asks from the script's execute call:
// the permission names that tool (its action) and its own input, still
// tied to the execute call; one without an input in its metadata gets
// the action and its resources. A permission of execute itself, and of any
// other tool, is named after its call.
func TestCodeModeNestedPermission(t *testing.T) {
	m := newMapper(testRoot, testDir, nil)
	m.Handle(event(t, evToolInputStarted, map[string]any{"sessionID": testRoot, "assistantMessageID": "msg_r", "id": "call_x", "name": codeModeTool}))
	m.Handle(event(t, evToolCalled, map[string]any{"sessionID": testRoot, "assistantMessageID": "msg_r", "id": "call_x",
		"input": map[string]any{"code": "await tools.koecode.remove_process({process: 'demo'})"}}))
	asked := func(id, action string, metadata any) provider.Event {
		t.Helper()
		data := map[string]any{"id": id, "sessionID": testRoot, "action": action, "resources": []string{"*"}, "save": []string{"*"},
			"source": map[string]any{"type": "tool", "messageID": "msg_r", "id": "call_x"}}
		if metadata != nil {
			data["metadata"] = metadata
		}
		evs := m.Handle(event(t, evPermissionAsked, data))
		if len(evs) == 0 || evs[len(evs)-1].Kind != provider.EvPermissionRequested {
			t.Fatalf("permission %s: %+v", id, evs)
		}
		return evs[len(evs)-1]
	}
	for _, c := range []struct {
		id, action string
		metadata   any
		tool       string
		input      string
	}{
		{"per_1", "koecode_remove_process", map[string]any{"input": map[string]any{"process": "demo"}}, "koecode_remove_process", `{"process":"demo"}`},
		{"per_2", "koecode_define_process", map[string]any{}, "koecode_define_process", `{"action":"koecode_define_process","resources":["*"]}`},
		{"per_3", codeModeTool, nil, codeModeTool, `{"code":"await tools.koecode.remove_process({process: 'demo'})"}`},
	} {
		ev := asked(c.id, c.action, c.metadata)
		if ev.Tool != c.tool || string(ev.Input) != c.input || ev.ToolCallID != "msg_r/call_x" || !ev.AllowAlways {
			t.Errorf("%s: tool %q input %s call %q, want %q %s", c.id, ev.Tool, ev.Input, ev.ToolCallID, c.tool, c.input)
		}
		m.Handle(replied(t, c.id, "once"))
	}

	// Another tool's permission is still named after its call.
	m.Handle(event(t, evToolInputStarted, map[string]any{"sessionID": testRoot, "assistantMessageID": "msg_r", "id": "call_e", "name": "edit"}))
	m.Handle(event(t, evToolCalled, map[string]any{"sessionID": testRoot, "assistantMessageID": "msg_r", "id": "call_e", "input": map[string]any{"path": "/outside/a.txt"}}))
	evs := m.Handle(event(t, evPermissionAsked, map[string]any{"id": "per_4", "sessionID": testRoot, "action": "external_directory",
		"resources": []string{"/outside/a.txt"}, "metadata": map[string]any{"input": map[string]any{"other": true}},
		"source": map[string]any{"type": "tool", "messageID": "msg_r", "id": "call_e"}}))
	if len(evs) == 0 || evs[len(evs)-1].Tool != "edit" || string(evs[len(evs)-1].Input) != `{"path":"/outside/a.txt"}` {
		t.Errorf("edit's permission %+v", evs)
	}
}
