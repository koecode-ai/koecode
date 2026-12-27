// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

// TestContract: Claude Code's sessions keep provider.Session's contract
// (providertest.CheckContract). Each PermissionRequest hook is paired
// with its call (tuihooks.Requests); the CLI shows its oldest request, and keys
// answer only that one, so an answer to the newer is refused with nothing
// typed. The session keeps no turn: the engine's state machine does, and
// cancels only a turn it shows.
func TestContract(t *testing.T) {
	open := func(t *testing.T) (*session, *fakePTY) {
		s := newSession(provider.SessionConfig{}, Options{Typing: fastTyping()})
		t.Cleanup(s.Queue.Close)
		go func() {
			for range s.Queue.Out() {
			}
		}()
		pty := &fakePTY{}
		s.Attach(pty)
		return s, pty
	}
	providertest.CheckContract(t, providertest.Contract{
		Idle: func(t *testing.T) provider.Session { s, _ := open(t); return s },
		Asking: func(t *testing.T) (provider.Session, string, string) {
			s, pty := open(t)
			for _, call := range []struct{ id, cmd string }{{"toolu_1", "ls"}, {"toolu_2", "pwd"}} {
				s.OnHook(tuihooks.HookEvent{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: call.id, ToolInput: []byte(`{"command":"` + call.cmd + `"}`)})
			}
			for _, cmd := range []string{"ls", "pwd"} {
				s.OnHook(tuihooks.HookEvent{HookEventName: "PermissionRequest", ToolName: "Bash", ToolInput: []byte(`{"command":"` + cmd + `"}`)})
			}
			// The refused answer typed nothing: only the two answers' keys.
			t.Cleanup(func() {
				if writes, _, _ := pty.Typed(); strings.Join(writes, "|") != "1|1" {
					t.Errorf("keys typed %q, want one answer per request", writes)
				}
			})
			return s, "toolu_1", "toolu_2"
		},
		OldestOnly:    true,
		NoTurnUnknown: true,
	})
}

// TestReplies: Claude Code's replies reach the session once and whole
// (providertest.CheckReplies), fakeclaude running in a terminal as the
// engine runs the CLI. The CLI streams a reply only to its terminal (the
// chunks printed) and writes it whole to its transcript, where the
// session reads it; a reply cut by Escape is not written, so none comes.
func TestReplies(t *testing.T) {
	interrupted := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "text", "text": "[Request interrupted by user]"},
	}}}
	printed := func(text string) []script.Step {
		var steps []script.Step
		for _, c := range providertest.Chunks(text, providertest.MinChunks) {
			steps = append(steps, script.Print(c), script.Sleep(5))
		}
		return steps
	}
	scripts := map[providertest.Script][]script.Step{
		providertest.ScriptChunked: append(printed(providertest.ChunkedReply), script.Say(providertest.ChunkedReply), script.Stop()),
		providertest.ScriptToolBetween: {
			script.Say(providertest.ToolBetween[0]),
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Response: map[string]any{"stdout": "main.go"}}},
			script.Say(providertest.ToolBetween[1]),
			script.Stop(),
		},
		providertest.ScriptCut: append(printed(providertest.ChunkedReply),
			script.Step{AwaitKey: true,
				Cases:   map[string][]script.Step{"\x1b": {{Transcript: interrupted}}},
				Default: []script.Step{script.Say("not cut"), script.Stop()}}),
	}
	logs := map[provider.Session]string{}
	providertest.CheckReplies(t, providertest.Replies{
		Open: func(t *testing.T, sc providertest.Script) provider.Session {
			path := filepath.Join(t.TempDir(), "script.json")
			if err := (script.Script{Turns: [][]script.Step{scripts[sc]}}).Write(path); err != nil {
				t.Fatal(err)
			}
			p, log := fakeProvider(t, script.EnvScript+"="+path)
			r := providertest.NewRig(t)
			s, err := r.Open(p, nil, "s1", provider.SessionConfig{})
			if err != nil {
				t.Fatal(err)
			}
			s.Attach(r.StartAgent(s, "s1", ""))
			providertest.NextEvent(t, s)
			logs[s] = log
			return s
		},
		Sent: func(t *testing.T, s provider.Session) string {
			// The fake logs the prompt it read, then prints the reply's
			// chunks (a few milliseconds) and waits for a key.
			testutil.Eventually(t, "the prompt at the fake", 10*time.Second, func() bool {
				b, _ := os.ReadFile(logs[s])
				return bytes.Contains(b, []byte("prompt 1 ("))
			})
			time.Sleep(300 * time.Millisecond)
			return ""
		},
	})
}
