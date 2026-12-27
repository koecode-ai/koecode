// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// `koecode serve` with a local client (info, a project, a session and a
// turn with a tool and a reply), and a permission granted, one denied and a
// question answered.

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestE2ELocalClientTurn: a local client's info, project, session and a
// turn with a tool and a reply.
func TestE2ELocalClientTurn(t *testing.T) {
	e := startEngine(t, script.Script{Turns: [][]script.Step{{
		{Tool: &script.ToolCall{Name: "Read", Input: map[string]any{"file_path": "/etc/hosts"}}},
		script.Say("Hecho: {{prompt}}"),
		script.Stop(),
	}}})

	info := clientJSON[koewire.EngineInfoResult](t, e, "info")
	if info.Engine.EngineName != e.name || info.Engine.EngineID == "" {
		t.Fatalf("info %+v", info)
	}
	code, out, errOut := e.client(t, "info")
	if code != 0 || !strings.Contains(out, "Engine: "+e.name+" (engine_id "+info.Engine.EngineID+")") || !strings.Contains(out, "local socket") || !strings.Contains(out, "Protocol: 5 (min 5)") {
		t.Fatalf("info: %d\n%s%s", code, out, errOut)
	}

	proj := clientJSON[koewire.Project](t, e, "project", "create", "Proyecto", e.cwd)
	if projects := clientJSON[[]koewire.Project](t, e, "projects"); len(projects) != 1 || projects[0].ID != proj.ID || projects[0].Name != "Proyecto" {
		t.Fatalf("projects %+v", projects)
	}
	s := clientJSON[koewire.Session](t, e, "session", "create", "Proyecto", "--name", "s1")
	if s.Name != "s1" || client.Deref(s.ProjectID) != proj.ID || s.Status == koewire.SessionStatusStopped {
		t.Fatalf("session %+v", s)
	}
	e.waitState(t, s.ID, "ready")

	turn := clientJSON[client.Turn](t, e, "send", "s1", "hola", "motor", "--wait")
	if turn.Outcome != client.OutcomeFinished || turn.Response != "Hecho: hola motor" {
		t.Fatalf("turn %+v\n%s", turn, e.logs())
	}
	if len(turn.Tools) != 1 || turn.Tools[0].Name != "Read" || turn.Tools[0].State != koewire.ChatToolStateSucceeded {
		t.Fatalf("tools %+v", turn.Tools)
	}

	// The readable form of the same commands.
	code, out, errOut = e.client(t, "sessions")
	if code != 0 || !strings.Contains(out, s.ID) || !strings.Contains(out, "ready") {
		t.Fatalf("sessions: %d\n%s%s", code, out, errOut)
	}
	code, out, errOut = e.client(t, "history", "s1")
	if code != 0 || !strings.Contains(out, "[user] hola motor") || !strings.Contains(out, "Hecho: hola motor") {
		t.Fatalf("history: %d\n%s%s", code, out, errOut)
	}
}

// TestE2EPermissionsAndQuestion: a permission granted, one denied and a
// question answered.
func TestE2EPermissionsAndQuestion(t *testing.T) {
	e := startEngine(t, script.Script{Turns: [][]script.Step{
		// A permission, granted.
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
			script.Say("Listado"),
			script.Stop(),
		},
		// A permission, denied: the CLI aborts the turn.
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "rm -rf /tmp/x"}, Permission: true}},
			script.Say("no debería llegar"),
			script.Stop(),
		},
		// A question: the fake says the key it got (option 1 is key 2).
		{
			{Tool: &script.ToolCall{Name: "AskUserQuestion", Question: true, Input: map[string]any{"questions": []any{map[string]any{
				"question": "¿Qué color?", "header": "Color", "multiSelect": false,
				"options": []any{map[string]any{"label": "Rojo"}, map[string]any{"label": "Azul"}},
			}}}, After: []script.Step{script.Say("Elegiste {{answer}}")}}},
			script.Stop(),
		},
	}})
	s := e.newSession(t, "s2")

	t.Run("granted", func(t *testing.T) {
		ch := clientAsync[client.Turn](t, e, "send", s.ID, "lista", "--wait")
		e.waitState(t, s.ID, "waiting permission")
		res := clientJSON[map[string]any](t, e, "permission", "s2", "allow")
		if res["decision"] != "allow" {
			t.Fatalf("result %+v", res)
		}
		turn := await(t, ch, "the turn")
		if turn.Outcome != client.OutcomeFinished || turn.Response != "Listado" {
			t.Fatalf("turn %+v", turn)
		}
		if len(turn.Permissions) != 1 || turn.Permissions[0].Tool != "Bash" {
			t.Fatalf("permissions %+v", turn.Permissions)
		}
		if len(turn.Tools) != 1 || turn.Tools[0].Name != "Bash" || turn.Tools[0].State == koewire.ChatToolStateRunning {
			t.Fatalf("tools %+v", turn.Tools)
		}
	})

	t.Run("denied", func(t *testing.T) {
		ch := clientAsync[client.Turn](t, e, "send", s.ID, "borra", "--wait")
		e.waitState(t, s.ID, "waiting permission")
		code, out, errOut := e.client(t, "permission", s.ID, "deny")
		if code != 0 || !strings.Contains(out, "Permission denied.") {
			t.Fatalf("deny: %d\n%s%s", code, out, errOut)
		}
		turn := await(t, ch, "the turn")
		if turn.Outcome != client.OutcomeDenied || strings.Contains(turn.Response, "no debería llegar") {
			t.Fatalf("turn %+v", turn)
		}
		e.waitState(t, s.ID, "ready")
	})

	t.Run("question", func(t *testing.T) {
		ch := clientAsync[client.Turn](t, e, "send", s.ID, "elige", "--wait")
		e.waitState(t, s.ID, "waiting permission")
		code, out, errOut := e.client(t, "answer", s.ID, "1")
		if code != 0 || !strings.Contains(out, "Answered option 1.") {
			t.Fatalf("answer: %d\n%s%s", code, out, errOut)
		}
		turn := await(t, ch, "the turn")
		if turn.Outcome != client.OutcomeFinished || turn.Response != "Elegiste 2" {
			t.Fatalf("turn %+v", turn)
		}
		if len(turn.Permissions) != 1 || turn.Permissions[0].Question == nil {
			t.Fatalf("question %+v", turn.Permissions)
		}
	})

	// The history keeps the granted turn and the question, not what the
	// denial stopped.
	joined := historyText(clientJSON[koewire.ChatHistoryResult](t, e, "history", s.ID))
	for _, want := range []string{"user:lista", "assistant:Listado", "assistant:Elegiste 2"} {
		if !strings.Contains(joined, want) {
			t.Errorf("history lacks %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "no debería llegar") {
		t.Errorf("history holds the denied reply:\n%s", joined)
	}
}
