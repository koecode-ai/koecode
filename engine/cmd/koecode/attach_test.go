// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Tests of `koecode client attach` (interactive mode and reconnection)
// against `koecode serve` running fakeclaude. The keys come
// from a pipe, so there is no real TTY: no raw mode, no echo.

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// attachRun is a running `koecode client attach`.
type attachRun struct {
	in        *io.PipeWriter
	out, errb lockedBuffer
	done      chan int
}

func (r *serveRun) attach(t *testing.T, args ...string) *attachRun {
	t.Helper()
	pr, pw := io.Pipe()
	a := &attachRun{in: pw, done: make(chan int, 1)}
	env := &cliEnv{hooks: testHooks, stdin: pr, stdout: &a.out, stderr: &a.errb}
	full := append([]string{"client", "attach"}, args...)
	full = append(full, "--data-dir", r.data, "--socket", r.sock)
	go func() { a.done <- dispatch(env, full) }()
	t.Cleanup(func() {
		pw.Close()
		select {
		case <-a.done:
		case <-time.After(10 * time.Second):
			t.Errorf("attach %v did not end", args)
		}
	})
	return a
}

func (a *attachRun) keys(t *testing.T, s string) {
	t.Helper()
	done := make(chan error, 1)
	go func() { _, err := a.in.Write([]byte(s)); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("keys %q: %v", s, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("keys %q not read", s)
	}
}

func (a *attachRun) waitOut(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !strings.Contains(a.out.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("attach output lacks %q:\n%s\nstderr:\n%s", want, a.out.String(), a.errb.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// leave presses keys that end attach and checks its exit code.
func (a *attachRun) leave(t *testing.T, keys string) {
	t.Helper()
	a.keys(t, keys)
	select {
	case code := <-a.done:
		a.done <- code // for the cleanup
		if code != 0 {
			t.Fatalf("attach ended with %d\n%s\n%s", code, a.out.String(), a.errb.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("attach did not leave on %q", keys)
	}
}

// events are the JSON lines of attach --json of one type.
func (a *attachRun) events(t *testing.T, typ string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(a.out.String(), "\n") {
		if l == "" {
			continue
		}
		var e struct {
			Type    string         `json:"type"`
			Message map[string]any `json:"message"`
		}
		if err := json.Unmarshal([]byte(l), &e); err != nil {
			t.Fatalf("not a JSON line: %q", l)
		}
		if e.Type == typ {
			out = append(out, e.Message)
		}
	}
	return out
}

// newAttachSession creates a session and waits until it is ready.
func newAttachSession(t *testing.T, r *serveRun, name string) koewire.Session {
	t.Helper()
	if projects := clientJSON[[]koewire.Project](t, r, "projects"); len(projects) == 0 {
		clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	}
	s := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", name)
	waitState(t, r, s.ID, "ready")
	return s
}

func TestClientAttachChat(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{
		{
			{Tool: &script.ToolCall{Name: "Read", Input: map[string]any{"file_path": "/etc/hosts"}}},
			script.Say("Hecho: {{prompt}}"),
			script.Stop(),
		},
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
			script.Say("Listado"),
			script.Stop(),
		},
		{
			{Tool: &script.ToolCall{Name: "AskUserQuestion", Question: true, Input: map[string]any{"questions": []any{map[string]any{
				"question": "¿Qué color?", "header": "Color", "multiSelect": false,
				"options": []any{map[string]any{"label": "Rojo"}, map[string]any{"label": "Azul"}},
			}}}, After: []script.Step{script.Say("Elegiste {{answer}}")}}},
			script.Stop(),
		},
		{
			script.Print("\r\n● escrito en la terminal\r\n"),
			script.Say("Desde la terminal: {{prompt}}"),
			script.Stop(),
		},
	}}
	r := startServe(t, sc)
	s := newAttachSession(t, r, "s1")

	watch := r.attach(t, "--watch")
	watch.waitOut(t, "watching the whole engine")
	a := r.attach(t, "s1")
	a.waitOut(t, "Attached to «s1» ("+s.ID+").")
	a.waitOut(t, "Keys:")

	// A turn with a tool and a reply.
	a.keys(t, "hola motor\n")
	a.waitOut(t, "Hecho: hola motor")
	for _, want := range []string{"› hola motor", "→ Read", "✓ Read", "— done"} {
		a.waitOut(t, want)
	}

	// A permission, granted with y.
	a.keys(t, "lista\n")
	a.waitOut(t, "! Permission for Bash")
	a.waitOut(t, "[y] allow")
	a.keys(t, "y")
	a.waitOut(t, "Listado")
	a.waitOut(t, "✓ permission granted")

	// A question, answered with its number.
	a.keys(t, "elige\n")
	a.waitOut(t, "? ¿Qué color?")
	a.waitOut(t, "[1] Azul")
	a.keys(t, "7") // not an option
	a.waitOut(t, "(no option 7)")
	a.keys(t, "1")
	a.waitOut(t, "Elegiste 2")

	// The agent's terminal: its scrollback, what is typed reaches the
	// agent, and Ctrl-] comes back to the chat with what came meanwhile.
	a.keys(t, "\x1d")
	a.waitOut(t, "[agent terminal: Ctrl-] goes back to the chat]")
	a.waitOut(t, "✻ fakeclaude")
	a.keys(t, "escrito\r")
	a.waitOut(t, "● escrito en la terminal")
	testutil.Eventually(t, "the turn typed in the terminal", 20*time.Second, func() bool {
		h := clientJSON[koewire.ChatHistoryResult](t, r, "history", s.ID)
		for _, it := range h.Items {
			if it.Assistant != nil && it.Assistant.Text == "Desde la terminal: escrito" {
				return true
			}
		}
		return false
	})
	a.keys(t, "\x1d")
	a.waitOut(t, "[back to the chat]")
	a.waitOut(t, "Desde la terminal: escrito")

	// --watch saw it all, with the session's name, without taking part.
	for _, want := range []string{"«s1»", "Hecho: hola motor", "→ Read", "state: working", "! Permission for Bash", "✓ permission granted", "Elegiste 2"} {
		watch.waitOut(t, want)
	}
	if strings.Contains(watch.out.String(), "● escrito en la terminal") {
		t.Error("--watch printed terminal output")
	}

	a.leave(t, "\x04")
	watch.leave(t, "\x04")
	// The last turn's reply shows in the history before the turn ends:
	// the session goes back to ready a moment later.
	testutil.EventuallyEvery(t, "the session ready after leaving", 20*time.Second, 200*time.Millisecond, func() bool {
		code, out, _ := r.clientCLI(t, "sessions")
		return code == 0 && strings.Contains(out, "ready")
	})
}

func TestClientAttachTerminalViewers(t *testing.T) {
	r := startServe(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}})
	s := newAttachSession(t, r, "t1")

	// A watches the terminal and drives it; B joins as a viewer that asks
	// to drive (--json to see the driver changes).
	a := r.attach(t, s.ID, "--terminal")
	a.waitOut(t, "✻ fakeclaude")
	b := r.attach(t, s.ID, "--terminal", "--json")
	b.waitOut(t, `"type":"terminal.driver"`)
	// The screen it subscribed to, for scripts that read --json.
	if sub := b.events(t, "terminal.subscribed"); len(sub) != 1 || sub[0]["buffer"] == nil {
		t.Fatalf("attach --terminal --json: terminal.subscribed %v", sub)
	}
	drivers := func() map[string]bool {
		set := map[string]bool{}
		for _, m := range b.events(t, "terminal.driver") {
			if id, _ := m["driver_client_id"].(string); id != "" {
				set[id] = true
			}
		}
		return set
	}
	// A types: it drives again, and both keep watching; B gets the
	// terminal's output as terminal.out streams (no seq).
	a.keys(t, "hola\r")
	testutil.Eventually(t, "the driver to change", 20*time.Second, func() bool { return len(drivers()) >= 2 })
	a.waitOut(t, "● ok")
	testutil.Eventually(t, "terminal.out for B", 20*time.Second, func() bool { return len(b.events(t, "terminal.out")) > 0 })
	if strings.Contains(a.out.String(), "[the agent's terminal") {
		t.Fatal("a multi-viewer subscriber left the terminal")
	}
	for _, l := range strings.Split(b.out.String(), "\n") {
		if strings.Contains(l, `"type":"terminal.out"`) && strings.Contains(l, `"seq"`) {
			t.Fatalf("terminal.out with a seq: %s", l)
		}
	}

	a.leave(t, "\x1d\x04")
	a.waitOut(t, "[back to the chat]")
	b.leave(t, "\x1d\x04")
}
