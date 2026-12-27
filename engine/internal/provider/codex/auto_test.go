// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// autoTurn is the start of a recorded turn t1.
var autoTurn = []string{
	`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
	`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
	`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
}

// autoEnd ends turn t1.
const autoEnd = `{"kind":"server","message":{"method":"turn/completed","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"completed","error":null}}}}`

// commandApproval is a recorded command approval id of item with params
// extra (JSON fields after the item's).
func commandApproval(id int, item, extra string) string {
	return `{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":` + strconv.Itoa(id) +
		`,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"` + item + `","startedAtMs":1,` + extra + `}}}`
}

// replied waits for the session's answer to id, then the server resolves it.
func replied(id int) []string {
	n := strconv.Itoa(id)
	return []string{
		`{"kind":"client","message":{"id":` + n + `,"result":{}}}`,
		`{"kind":"server","message":{"method":"serverRequest/resolved","params":{"threadId":"{{thread}}","requestId":` + n + `}}}`,
	}
}

// Codex's presets on thread/start and thread/resume, the whole parameters:
// a mode changes only the approval policy, the sandbox and the reviewer.
// default and autoMode are the same preset, reviewed by the person and by
// the reviewer agent, each asked for by name; the other modes, and no mode,
// name nobody.
func TestAutoPolicyOnStartAndResume(t *testing.T) {
	for _, c := range []struct {
		mode              koewire.PermissionMode
		approval, sandbox string
		reviewer          string
	}{
		{"", "on-request", "workspace-write", ""},
		{provider.PermissionModeAuto, "on-request", "workspace-write", "auto_review"},
		{koewire.PermissionModeAcceptEdits, "on-request", "workspace-write", ""},
		{koewire.PermissionModeDefault, "on-request", "workspace-write", "user"},
		{koewire.PermissionModePlan, "never", "read-only", ""},
		{koewire.PermissionModeBypassPermissions, "never", "danger-full-access", ""},
	} {
		t.Run(string(c.mode), func(t *testing.T) {
			r := newRig(t, "")
			cfg := provider.SessionConfig{PermissionMode: c.mode, Model: "m", SystemPrompt: "sys"}
			s := r.mustOpen("s1", cfg)
			thread := providertest.NextEvent(t, s).AgentSessionID
			_ = s.Close()
			cfg.AgentSessionID = thread
			providertest.NextEvent(t, r.mustOpen("s2", cfg))
			for method, want := range map[string]map[string]any{
				"thread/start":  {"sessionStartSource": "startup"},
				"thread/resume": {"threadId": thread, "excludeTurns": true},
			} {
				want["cwd"], want["model"], want["developerInstructions"] = r.Cwd, "m", agenttext.Codex.Compose("sys", false, nil)
				want["approvalPolicy"], want["sandbox"] = c.approval, c.sandbox
				if c.reviewer != "" {
					want["approvalsReviewer"] = c.reviewer
				}
				if got := r.params(method, 0); !reflect.DeepEqual(got, want) {
					t.Errorf("%s: got %v, want %v", method, got, want)
				}
			}
		})
	}
}

// A thread whose policy in effect is not the one asked leaves a warning
// with both; one that matches leaves none.
func TestEffectivePolicyMismatchLogged(t *testing.T) {
	for _, c := range []struct {
		name, effective string
		want            []string
	}{
		{"matches", "", nil},
		{"differs", `{"approvalPolicy":"untrusted","approvalsReviewer":"user","sandbox":{"type":"readOnly"}}`, []string{
			"the thread's policy is not the one asked", "method=thread/start",
			`asked_approval="\"on-request\""`, `effective_approval="\"untrusted\""`,
			"asked_sandbox=workspace-write", "effective_sandbox=readOnly",
			"asked_reviewer=auto_review", "effective_reviewer=user"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, "", script.EnvEffective+"="+c.effective)
			var log syncBuffer
			r.p.log = slog.New(slog.NewTextHandler(&log, nil))
			s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: provider.PermissionModeAuto})
			providertest.NextEvent(t, s)
			got := log.String()
			if c.want == nil && strings.Contains(got, "not the one asked") {
				t.Fatalf("warned: %s", got)
			}
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Fatalf("log lacks %q: %s", w, got)
				}
			}
		})
	}
}

// Every escalation that reaches the session is a card, in every mode
// Codex has: the engine never judges a
// command or a host, so neither git status in the folder nor network to
// this machine is answered without the person. A command's «always» is
// Codex's own rule (acceptWithExecpolicyAmendment).
func TestEscalationsAreCards(t *testing.T) {
	for _, mode := range []koewire.PermissionMode{"", koewire.PermissionModeDefault, provider.PermissionModeAuto} {
		t.Run(string(mode), func(t *testing.T) {
			lines := append(append([]string{}, autoTurn...), commandApproval(5, "c1", `"command":"git status"`))
			lines = append(lines, replied(5)...)
			lines = append(lines, commandApproval(6, "c2", `"networkApprovalContext":{"host":"127.0.0.1","protocol":"http"},"reason":"network"`))
			lines = append(lines, replied(6)...)
			lines = append(lines, commandApproval(7, "c3", `"command":"git push","proposedExecpolicyAmendment":["git","push"]`))
			lines = append(lines, replied(7)...)
			lines = append(lines, autoEnd)
			r := newRig(t, writeRecording(t, lines...))
			s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: mode})
			providertest.NextEvent(t, s)
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
				t.Fatal(err)
			}
			for _, c := range []struct {
				id, item, text string
				always         bool
				want           string
			}{
				{"5", "c1", "git status", false, `{"decision":"decline"}`},
				{"6", "c2", "127.0.0.1", false, `{"decision":"accept"}`},
				{"7", "c3", "git push", true, `{"decision":{"acceptWithExecpolicyAmendment":{"execpolicy_amendment":["git","push"]}}}`},
			} {
				evs := until(t, s, provider.EvPermissionRequested)
				p := evs[len(evs)-1]
				if p.Permission.Text != c.text || p.ToolUseID != c.item+"/n:"+c.id || p.ToolCallID != c.item {
					t.Fatalf("card %+v, want %s", p, c.text)
				}
				if n := len(answers(t, r.log, c.id)); n != 0 {
					t.Fatalf("%s answered %d times without the person", c.text, n)
				}
				granted := c.want != `{"decision":"decline"}`
				if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: granted, Always: c.always, ToolUseID: p.ToolUseID}); err != nil {
					t.Fatal(err)
				}
				if got := result(t, answer(t, r.log, c.id)); got != c.want {
					t.Fatalf("%s answered %s, want %s", c.text, got, c.want)
				}
			}
			until(t, s, provider.EvProcessingFinished)
		})
	}
}

// KoeCode tools, by name only: a read-only tool (get_plan, list_tasks)
// runs without a card in every mode, plan too, while the knowledge tool
// (it also writes) is declined in plan; start_process offers «always», and once answered its later
// calls run without a card, marked; delete_session never offers it and
// asks again.
func TestKoeCodeToolAuto(t *testing.T) {
	elicit := func(id int, tool, params string) string {
		return `{"kind":"server","message":{"id":` + strconv.Itoa(id) + `,"method":"mcpServer/elicitation/request","params":{"threadId":"{{thread}}","turnId":"t1","serverName":"koecode","mode":"form","message":"run ` + tool + `?","requestedSchema":{"type":"object","properties":{}},"_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"` + tool + `","tool_params":` + params + `}}}}`
	}
	accept, decline := `{"action":"accept","content":{}}`, `{"action":"decline"}`

	t.Run("plan", func(t *testing.T) {
		lines := append(append([]string{}, autoTurn...),
			elicit(30, "get_plan", `{}`), elicit(31, "knowledge", `{"action":"search","query":"x"}`),
			elicit(32, "knowledge", `{"action":"save","text":"x"}`), elicit(33, "list_tasks", `{}`), autoEnd)
		r := newRig(t, writeRecording(t, lines...))
		s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: koewire.PermissionModePlan})
		providertest.NextEvent(t, s)
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
			t.Fatal(err)
		}
		if evs := until(t, s, provider.EvProcessingFinished); len(permissions(evs)) != 0 {
			t.Fatalf("shown: %v", kinds(evs))
		}
		for id, want := range map[string]string{"30": accept, "31": decline, "32": decline, "33": accept} {
			if got := result(t, answer(t, r.log, id)); got != want {
				t.Fatalf("request %s answered %s, want %s", id, got, want)
			}
		}
	})

	t.Run("always", func(t *testing.T) {
		mcpItem := func(event, id, tool, status string) string {
			return `{"kind":"server","message":{"method":"item/` + event + `","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"mcpToolCall","id":"` + id + `","server":"koecode","tool":"` + tool + `","arguments":{},"status":"` + status + `"}}}}`
		}
		lines := append(append([]string{}, autoTurn...), elicit(30, "start_process", `{"name":"web"}`))
		lines = append(lines, replied(30)...)
		lines = append(lines, mcpItem("started", "m2", "start_process", "inProgress"), elicit(31, "start_process", `{"name":"web"}`))
		lines = append(lines, `{"kind":"client","message":{"id":31,"result":{}}}`, mcpItem("completed", "m2", "start_process", "completed"),
			elicit(32, "delete_session", `{"session":"web"}`))
		lines = append(lines, replied(32)...)
		lines = append(lines, elicit(33, "delete_session", `{"session":"web"}`))
		lines = append(lines, replied(33)...)
		lines = append(lines, autoEnd)
		r := newRig(t, writeRecording(t, lines...))
		s := r.mustOpen("s1", provider.SessionConfig{})
		providertest.NextEvent(t, s)
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
			t.Fatal(err)
		}
		evs := until(t, s, provider.EvPermissionRequested)
		p := evs[len(evs)-1]
		if p.Tool != "mcp__koecode__start_process" || !p.AllowAlways {
			t.Fatalf("start_process card %+v", p)
		}
		if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, Always: true, ToolUseID: p.ToolUseID}); err != nil {
			t.Fatal(err)
		}
		evs = until(t, s, provider.EvPermissionRequested)
		for id, want := range map[string]string{"30": accept, "31": accept} {
			if got := result(t, answer(t, r.log, id)); got != want {
				t.Fatalf("request %s answered %s", id, got)
			}
		}
		var marked bool
		for _, ev := range ofKind(evs, provider.EvToolFinished) {
			marked = marked || ev.ToolUseID == "m2" && ev.Approval == provider.ApprovalAlways
		}
		if !marked {
			t.Fatalf("the remembered call is not marked: %+v", ofKind(evs, provider.EvToolFinished))
		}
		p = evs[len(evs)-1]
		if p.Tool != "mcp__koecode__delete_session" || len(permissions(evs)) != 1 {
			t.Fatalf("delete_session card %+v", p)
		}
		// The session layer answers an «always» on it as once
		// (provider.IsAlwaysAsked): it asks again.
		if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: p.ToolUseID}); err != nil {
			t.Fatal(err)
		}
		evs = until(t, s, provider.EvPermissionRequested)
		if p := evs[len(evs)-1]; p.Tool != "mcp__koecode__delete_session" {
			t.Fatalf("second delete_session %+v", p)
		}
	})
}
