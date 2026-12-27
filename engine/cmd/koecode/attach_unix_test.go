// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

func TestClientAttachReconnects(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{
		{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
		script.Say("Hecho tras reconectar"),
		script.Stop(),
	}, script.DefaultTurn()}}
	r := startServe(t, sc)
	newAttachSession(t, r, "r1")

	a := r.attach(t, "r1")
	a.waitOut(t, "Attached to «r1»")
	a.keys(t, "lista\n")
	a.waitOut(t, "! Permission for Bash")

	// The connection drops in the middle of the turn (SIGUSR1, as with the
	// real binary) while another client answers the permission: what
	// happened meanwhile arrives by resync or live, once.
	self, _ := os.FindProcess(os.Getpid())
	if err := self.Signal(syscall.SIGUSR1); err != nil {
		t.Fatal(err)
	}
	a.waitOut(t, "dropping the connection (SIGUSR1)")
	if code, out, errOut := r.clientCLI(t, "permission", "r1", "allow"); code != 0 {
		t.Fatalf("allow: %d\n%s%s", code, out, errOut)
	}
	a.waitOut(t, "reconnected to the engine over the local socket; resync from seq")
	a.waitOut(t, "resync complete:")
	a.waitOut(t, "Hecho tras reconectar")
	a.waitOut(t, "— done")
	time.Sleep(200 * time.Millisecond)
	out := a.out.String()
	if n := strings.Count(out, "Hecho tras reconectar"); n != 1 {
		t.Fatalf("the reply came %d times:\n%s", n, out)
	}
	if n := strings.Count(out, "✓ permission granted"); n != 1 {
		t.Fatalf("the permission result came %d times:\n%s", n, out)
	}

	// The new connection works: it watches the session again and a prompt
	// goes through.
	a.keys(t, "otra vez\n")
	a.waitOut(t, "Received: otra vez")
	a.leave(t, "\x03")
}
