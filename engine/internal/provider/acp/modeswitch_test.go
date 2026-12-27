// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// A session in plan changes to default while open with session/set_mode,
// in the same conversation; the modes it switches between are those the
// agent announced, and one it did not (Auto here) is refused.
func TestSetPermissionModeSetsAgentMode(t *testing.T) {
	r := newRig(t, script.Script{Modes: json.RawMessage(fakeModes)})
	s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionModePlan})
	conv := s.AgentSessionID()
	want := []koewire.PermissionMode{koewire.PermissionModeDefault, koewire.PermissionModeAcceptEdits, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions}
	if !slices.Equal(s.SwitchModes(), want) {
		t.Fatalf("switch modes %v, want %v", s.SwitchModes(), want)
	}
	if err := s.SetPermissionMode(context.Background(), provider.PermissionModeAuto); !errors.Is(err, provider.ErrModeUnavailable) {
		t.Fatalf("Auto the agent does not announce: %v", err)
	}
	if err := s.SetPermissionMode(context.Background(), koewire.PermissionModeDefault); err != nil {
		t.Fatal(err)
	}
	sent := script.Requests(t, r.log, "session/set_mode")
	if len(sent) != 2 || !strings.Contains(string(sent[1].Params), `"modeId":"default"`) ||
		!strings.Contains(string(sent[1].Params), `"sessionId":"`+conv+`"`) {
		t.Fatalf("set_mode %v, want plan then default on %s", sent, conv)
	}
	if s.AgentSessionID() != conv {
		t.Errorf("conversation %s, want %s", s.AgentSessionID(), conv)
	}
}

// An Auto that exists only by launch options does not change while open,
// and an agent that announces no modes has nothing to switch.
func TestSwitchModesNone(t *testing.T) {
	r := newRig(t, script.Script{Modes: json.RawMessage(fakeModes)})
	r.auto = Auto{Args: []string{"--x"}}
	if s := r.mustOpen(provider.SessionConfig{PermissionMode: provider.PermissionModeAuto}); len(s.SwitchModes()) != 0 {
		t.Errorf("Auto by launch options: switch modes %v", s.SwitchModes())
	}
	r = newRig(t, script.Script{})
	s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault})
	if len(s.SwitchModes()) != 0 {
		t.Errorf("no modes announced: switch modes %v", s.SwitchModes())
	}
	if err := s.SetPermissionMode(context.Background(), koewire.PermissionModePlan); !errors.Is(err, provider.ErrModeUnavailable) {
		t.Errorf("no modes announced: %v", err)
	}
}

// The mode switched while open is the one in force on the engine's side,
// not the one the session was launched with: launched in default and
// switched to plan, its writes and commands are turned down, and /clear
// keeps plan for the new conversation; launched in plan and switched to
// default, it writes.
func TestSwitchedModeIsInForce(t *testing.T) {
	steps := []script.Step{
		{Request: &script.Request{Method: "fs/write_text_file", Params: json.RawMessage(`{"path":"{{cwd}}/out.txt","content":"hello\n"}`)}},
		{Request: &script.Request{Method: "terminal/create", Params: json.RawMessage(`{"command":"true","cwd":"{{cwd}}"}`)}},
		{Text: "done"},
	}
	t.Run("default to plan", func(t *testing.T) {
		r := newRig(t, script.Script{Modes: json.RawMessage(fakeModes), Turns: []script.Turn{{Steps: steps}}})
		s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault})
		if err := s.SetPermissionMode(context.Background(), koewire.PermissionModePlan); err != nil {
			t.Fatal(err)
		}
		prompt(t, s, "write")
		if w := script.Answers(t, r.log, "fs/write_text_file"); len(w) != 1 || w[0].Error == nil {
			t.Fatalf("write after switching to plan %+v", w)
		}
		if _, err := os.Stat(filepath.Join(r.Cwd, "out.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("written in plan: %v", err)
		}
		if c := script.Answers(t, r.log, "terminal/create"); len(c) != 1 || c[0].Error == nil {
			t.Fatalf("command after switching to plan %+v", c)
		}
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "/clear"}); err != nil {
			t.Fatal(err)
		}
		until(t, s, provider.EvStarted)
		sent := script.Requests(t, r.log, "session/set_mode")
		if last := sent[len(sent)-1]; !strings.Contains(string(last.Params), `"modeId":"plan"`) ||
			!strings.Contains(string(last.Params), `"sessionId":"`+s.AgentSessionID()+`"`) {
			t.Fatalf("the cleared conversation's mode %s, want plan", last.Params)
		}
		if s.PermissionMode() != koewire.PermissionModePlan {
			t.Fatalf("mode in force %s", s.PermissionMode())
		}
	})
	t.Run("plan to default", func(t *testing.T) {
		r := newRig(t, script.Script{Modes: json.RawMessage(fakeModes), Turns: []script.Turn{{Steps: steps}}})
		s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionModePlan})
		if err := s.SetPermissionMode(context.Background(), koewire.PermissionModeDefault); err != nil {
			t.Fatal(err)
		}
		prompt(t, s, "write")
		if w := script.Answers(t, r.log, "fs/write_text_file"); len(w) != 1 || w[0].Error != nil {
			t.Fatalf("write after switching to default %+v", w)
		}
		if _, err := os.Stat(filepath.Join(r.Cwd, "out.txt")); err != nil {
			t.Errorf("not written: %v", err)
		}
	})
}

// A KoeCode tool that changes something, allowed by its name in default,
// is shown as a card once the session switched to plan.
func TestSwitchedModeAsksKoeCodeTools(t *testing.T) {
	sc := script.Script{Modes: json.RawMessage(fakeModes), Turns: []script.Turn{{Steps: []script.Step{
		{ToolCall: &script.ToolCall{ID: "t1", Title: "mcp__koecode__create_task", Kind: "other"}},
		permissionStep(`{"toolCallId":"t1"}`, false),
		{Text: "done"},
	}}}}
	r := newRig(t, sc)
	s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault})
	if err := s.SetPermissionMode(context.Background(), koewire.PermissionModePlan); err != nil {
		t.Fatal(err)
	}
	_, shown := askedTurn(t, s, "go", deny)
	if len(shown) != 1 || shown[0] != "t1" {
		t.Fatalf("shown %v, want the create_task card", shown)
	}
}

func TestCopilotSwitchRevokesBeforePlan(t *testing.T) {
	const base = copilotMode + "agent"
	const plan = copilotMode + "plan"
	const options = `[{"id":"allow_all","category":"permissions","type":"select","currentValue":"on","options":[{"value":"on"},{"value":"off"}]}]`
	for _, tc := range []struct {
		name                  string
		rejectOff, rejectPlan bool
		target, want          koewire.PermissionMode
	}{
		{"manual", false, false, "default", "default"},
		{"plan", false, false, "plan", "plan"},
		{"manual refused", true, false, "default", "bypassPermissions"},
		{"off refused", true, false, "plan", "bypassPermissions"},
		{"plan refused", false, true, "plan", "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := script.Script{Modes: json.RawMessage(`{"currentModeId":"` + base + `","availableModes":[{"id":"` + base + `"},{"id":"` + plan + `"}]}`), ConfigOptions: json.RawMessage(options), Answers: map[string]script.Answer{}}
			sc.Answers["session/set_config_option:allow_all=on"] = script.Answer{Result: json.RawMessage(`{"configOptions":` + options + `}`)}
			if !tc.rejectOff {
				sc.Answers["session/set_config_option:allow_all=off"] = script.Answer{Result: json.RawMessage(`{"configOptions":` + strings.Replace(options, `"on"`, `"off"`, 1) + `}`)}
			}
			if tc.rejectPlan {
				sc.Answers["session/set_mode"] = script.Answer{Error: &script.Error{Code: -32602, Message: "not available"}}
			}
			r := newRig(t, sc)
			r.modeIDs = agentModeIDs("copilot")
			var warnings strings.Builder
			r.p.log = slog.New(slog.NewTextHandler(&warnings, &slog.HandlerOptions{Level: slog.LevelWarn}))
			s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionModeBypassPermissions})
			err := s.SetPermissionMode(t.Context(), tc.target)
			if (tc.rejectPlan || tc.rejectOff) && !strings.Contains(warnings.String(), "err=") {
				t.Fatal("missing ACP warning with error")
			}
			if (err != nil) != (tc.rejectOff || tc.rejectPlan) || s.PermissionMode() != tc.want {
				t.Fatalf("mode %s error %v", s.PermissionMode(), err)
			}
			if tc.rejectPlan {
				partial, ok := errors.AsType[*provider.PartialModeChange](err)
				if !ok || partial.Effective != tc.want {
					t.Fatal(err)
				}
			}
			var sent []string
			for _, line := range script.ReadLog(t, r.log) {
				m := line.Decode()
				if m.Method == "session/set_mode" {
					sent = append(sent, "plan")
				}
				if m.Method == "session/set_config_option" {
					var a struct{ Value string }
					if err := json.Unmarshal(m.Params, &a); err != nil {
						t.Fatal(err)
					}
					sent = append(sent, a.Value)
				}
			}
			want := []string{"on", "off"}
			if !tc.rejectOff && tc.target == "plan" {
				want = append(want, "plan")
			}
			if !slices.Equal(sent, want) {
				t.Fatalf("sent %v want %v", sent, want)
			}
		})
	}
}
