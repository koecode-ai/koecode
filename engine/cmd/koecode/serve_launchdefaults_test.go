// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The agents' default mode and model of the settings, applied at launch
// on a whole engine, for the agents whose fakes record what they get:
// Claude Code (fakeclaude's --permission-mode and --model), OpenCode
// (fakeopencode's permission config) and an ACP agent (the session/set_mode
// fakeacp reads). Codex is serve_agentlaunch_test.go's.

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/provider/opencode"
	fakeacp "koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	ocscript "koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// claudeLaunch is what one fakeclaude process got: --permission-mode and
// --model ("" when absent).
type claudeLaunch struct{ mode, model string }

// claudeLaunches are the fakeclaude processes started so far, in order,
// once there are n of them.
func claudeLaunches(t *testing.T, r *serveRun, n int) []claudeLaunch {
	t.Helper()
	var out []claudeLaunch
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		b, _ := os.ReadFile(r.fake.Log)
		out = out[:0]
		for _, line := range strings.Split(string(b), "\n") {
			_, rest, _ := strings.Cut(line, " ")
			switch {
			case strings.HasPrefix(rest, "start "):
				out = append(out, claudeLaunch{})
			case len(out) == 0:
			case strings.HasPrefix(rest, "permission-mode "):
				out[len(out)-1].mode = strings.TrimPrefix(rest, "permission-mode ")
			case strings.HasPrefix(rest, "model "):
				out[len(out)-1].model = strings.TrimPrefix(rest, "model ")
			}
		}
		if len(out) >= n {
			return out
		}
	}
	t.Fatalf("fakeclaude started %d times, want %d", len(out), n)
	return nil
}

func TestServeLaunchDefaultsClaudeCode(t *testing.T) {
	r := startServe(t, script.Script{})
	c := r.dialKoeWire(t)
	defer c.Close()
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	plan, edits, bypass := koewire.PermissionModePlan, koewire.PermissionModeAcceptEdits, koewire.PermissionModeBypassPermissions
	started := func(s koewire.Session) {
		t.Helper()
		waitShow(t, r, s.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) })
	}
	// Nothing saved: Claude Code's auto mode, and the CLI's model.
	started(createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID}))
	if got := claudeLaunches(t, r, 1)[0]; got != (claudeLaunch{"auto", ""}) {
		t.Fatalf("nothing saved: claude got %+v, want auto", got)
	}

	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "claude_code", PermissionMode: &plan, Model: ptrTo("opus")}},
	}))
	// Without its own mode and model: the agent's saved defaults.
	def := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID})
	started(def)
	if got := claudeLaunches(t, r, 2)[1]; got != (claudeLaunch{"plan", "opus"}) {
		t.Fatalf("session without its own: claude got %+v, want plan and opus", got)
	}
	// Its own: kept.
	own := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, PermissionMode: &edits, Model: ptrTo("sonnet")})
	started(own)
	if got := claudeLaunches(t, r, 3)[2]; got != (claudeLaunch{"acceptEdits", "sonnet"}) {
		t.Fatalf("session with its own: claude got %+v, want acceptEdits and sonnet", got)
	}

	// The defaults change: the first session resumes with the new ones,
	// the second keeps its own.
	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "claude_code", PermissionMode: &bypass, Model: ptrTo("haiku")}},
	}))
	for i, s := range []koewire.Session{def, own} {
		if code, _, errOut := r.clientCLI(t, "restart", s.ID); code != 0 {
			t.Fatalf("restart %s: %s", s.ID, errOut)
		}
		waitShow(t, r, s.ID, "running again", func(x koewire.Session) bool { return client.Ready(&x) })
		claudeLaunches(t, r, 4+i)
	}
	got := claudeLaunches(t, r, 5)
	if got[3] != (claudeLaunch{"bypassPermissions", "haiku"}) {
		t.Errorf("session without its own after the change: claude got %+v, want bypassPermissions and haiku", got[3])
	}
	if got[4] != (claudeLaunch{"acceptEdits", "sonnet"}) {
		t.Errorf("session with its own after the change: claude got %+v, want acceptEdits and sonnet", got[4])
	}

	// A model the agent does not announce is refused, and nothing changes.
	res := c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "claude_code", Model: ptrTo("no-such-model")}},
	})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("unknown model saved: %+v", res.Error)
	}
	if cc := settingsConfig(t, readSettings(t, c), "claude_code"); cc.Model == nil || *cc.Model != "haiku" {
		t.Fatalf("claude_code settings after a refused model: %+v", cc)
	}
}

func TestServeLaunchDefaultsOpenCode(t *testing.T) {
	oc, log := fakeprovider.New(t, "")
	r := startServeWith(t, script.Script{}, oc)
	c := r.dialKoeWire(t)
	defer c.Close()
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	plan, edits := koewire.PermissionModePlan, koewire.PermissionModeAcceptEdits

	// config is the config of a new OpenCode session, created with mode
	// (nil: none of its own).
	config := func(mode *koewire.PermissionMode) map[string]json.RawMessage {
		t.Helper()
		s := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("opencode"),
			PermissionMode: mode, Model: ptrTo(fakeprovider.Model)})
		waitShow(t, r, s.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) })
		var cfg map[string]json.RawMessage
		if err := json.Unmarshal(ocscript.ReadConfig(t, log), &cfg); err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	permission := func(mode *koewire.PermissionMode) []byte { return config(mode)["permissions"] }
	want := func(mode koewire.PermissionMode) []byte {
		b, _ := json.Marshal(opencode.Permissions(mode, false))
		return b
	}
	// Plan and default share the permission, so the mode can change on the
	// same server: plan is the default agent, and its own rule denies edits.
	isPlan := func(cfg map[string]json.RawMessage) bool {
		return string(cfg["default_agent"]) == `"plan"` &&
			string(cfg["agents"]) == `{"plan":{"permissions":[{"action":"edit","resource":"*","effect":"deny"}]}}`
	}

	// Nothing saved: OpenCode has no Auto, so nothing is asked.
	if got := permission(nil); !bytes.Equal(got, want(koewire.PermissionModeBypassPermissions)) {
		t.Fatalf("no default saved: permission\n%s\nwant bypassPermissions'\n%s", got, want(koewire.PermissionModeBypassPermissions))
	}
	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "opencode", PermissionMode: &plan}},
	}))
	if got := config(nil); !bytes.Equal(got["permissions"], want(koewire.PermissionModeDefault)) || !isPlan(got) {
		t.Fatalf("default plan: config\n%s %s %s\nwant default's permissions\n%s\nwith the plan agent by default, denying edits",
			got["permissions"], got["agents"], got["default_agent"], want(koewire.PermissionModeDefault))
	}
	if got := permission(&edits); !bytes.Equal(got, want(edits)) {
		t.Fatalf("own acceptEdits (run as default): permission\n%s\nwant\n%s", got, want(edits))
	}
	// OpenCode announces no models: a default model is refused.
	res := c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "opencode", Model: ptrTo(fakeprovider.Model)}},
	})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Fatalf("model saved for OpenCode: %+v", res.Error)
	}
}

// fakeACPModes are the modes the fake ACP agent announces: Gemini's.
const fakeACPModes = `{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"},{"id":"autoEdit","name":"Auto edit"},{"id":"plan","name":"Plan"}]}`

func TestServeLaunchDefaultsACP(t *testing.T) {
	path := newAgentPath(t)
	log := path.install(t, "gemini", fakeacp.Script{Modes: json.RawMessage(fakeACPModes)})
	r := startServeAt(t, t.TempDir(), t.TempDir(), script.Script{}, path.hooks)
	c := r.dialKoeWire(t)
	defer c.Close()
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	edits, def := koewire.PermissionModeAcceptEdits, koewire.PermissionModeDefault

	// setModes are the modes the engine selected so far, after a new
	// gemini session created with mode (nil: none of its own) is ready.
	setModes := func(mode *koewire.PermissionMode) []string {
		t.Helper()
		s := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Agent: ptrTo("gemini"), PermissionMode: mode})
		waitShow(t, r, s.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) })
		var out []string
		for _, m := range fakeacp.Requests(t, log, "session/set_mode") {
			var p struct {
				ModeID string `json:"modeId"`
			}
			_ = json.Unmarshal(m.Params, &p)
			out = append(out, p.ModeID)
		}
		return out
	}

	rpctest.Decode[koewire.AgentsUpdateSettingsResult](t, c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
		Agents: []koewire.AgentConfigUpdate{{ID: "gemini", PermissionMode: &edits}},
	}))
	if got := setModes(nil); len(got) != 1 || got[0] != "autoEdit" {
		t.Fatalf("default acceptEdits: modes selected %v, want [autoEdit]", got)
	}
	// Its own default mode: the agent's mode is left as it is.
	if got := setModes(&def); len(got) != 1 {
		t.Fatalf("own default mode: modes selected %v, want only the first session's autoEdit", got)
	}
	if g := settingsConfig(t, readSettings(t, c), "gemini"); g.PermissionMode == nil || *g.PermissionMode != edits {
		t.Fatalf("gemini settings after a session with its own mode: %+v", g)
	}
}
