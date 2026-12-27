// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package qwen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/fakeqwen/script"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/enginetest"
)

// TestContract: Qwen Code's sessions keep provider.Session's contract
// (providertest.CheckContract), fakeqwen replaying the permission
// recording in the session's terminal as the engine runs the CLI. The
// session follows the turn from the CLI's hooks, so an idle cancel is
// provider.ErrNoTurn with nothing pressed. Each request is answered on the
// input file by its own id, in any order: the newer before the older, and
// one naming none of several is not pending. The second request open is
// added to the replay's own (control_request of call_1_0) as the dual
// output would give it.
func TestContract(t *testing.T) {
	bin := script.Build(t)
	server := hooktest.StartServer(t)
	open := func(t *testing.T) (*session, *providertest.EventLog) {
		t.Helper()
		log := filepath.Join(t.TempDir(), "fake.log")
		t.Cleanup(func() {
			if t.Failed() {
				b, _ := os.ReadFile(log)
				t.Logf("fakeqwen log:\n%s", b)
			}
		})
		p := New(Options{Executable: bin, Shell: "/bin/sh", Typing: fastTyping(),
			Server: func() (*tuihooks.HookServer, error) { return server, nil },
			Env: append(enginetest.HomeEnv(t.TempDir()), script.EnvRecording+"=permission", script.EnvInputPoll+"=20ms",
				script.EnvLog+"="+log, defaultsVar+"="+filepath.Join(t.TempDir(), "none.json"))})
		r := providertest.NewRig(t)
		ps, err := r.Open(p, nil, "s1", provider.SessionConfig{})
		if err != nil {
			t.Fatal(err)
		}
		s := ps.(*session)
		events := providertest.NewEventLog(t, 10*time.Second)
		events.Follow(s)
		s.Attach(r.StartAgent(s, "s1", ""))
		events.Next(provider.EvStarted)
		return s, events
	}
	providertest.CheckContract(t, providertest.Contract{
		Idle: func(t *testing.T) provider.Session { s, _ := open(t); return s },
		Asking: func(t *testing.T) (provider.Session, string, string) {
			s, events := open(t)
			if err := s.SendPrompt(t.Context(), provider.Prompt{Text: "[run] Create the marker file.", NewTurn: true}); err != nil {
				t.Fatal(err)
			}
			if ev := events.Next(provider.EvPermissionRequested); ev.ToolUseID != "call_1_0" {
				t.Fatalf("request about %q, want call_1_0", ev.ToolUseID)
			}
			s.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", SessionID: s.AgentSessionID(), ToolName: "run_shell_command",
				ToolInput: []byte(`{"command":"ls"}`), ToolUseID: "toolu_call_9", ToolCallID: "call_9"})
			tuihooks.ReadStream(strings.NewReader(controlRequestLine("r-9", "call_9")+"\n"), tuihooks.StreamConfig{},
				tuihooks.StreamHandler{Line: s.StreamLine})
			events.Next(provider.EvPermissionRequested)
			return s, "call_1_0", "call_9"
		},
	})
}
