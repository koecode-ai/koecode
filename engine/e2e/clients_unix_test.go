// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && unix

package e2e

// A client cut in the middle of a turn that gets back what it missed with
// resync, once each. The connection is cut with SIGUSR1, which `client
// attach` handles on Unix only.

import (
	"regexp"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

var replayedRE = regexp.MustCompile(`resync complete: (\d+) events replayed`)

// TestE2EReconnectResync: a client cut in the middle of a turn gets back
// what it missed with resync.
func TestE2EReconnectResync(t *testing.T) {
	e := startEngine(t, script.Script{Turns: [][]script.Step{{
		script.Say("Empiezo"),
		{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
		script.Say("Hecho tras reconectar"),
		script.Stop(),
	}, script.DefaultTurn()}})
	s := e.newSession(t, "r1")

	// A is the client that will be cut; W watches the same session the
	// whole time and is the reference.
	a := e.attach(t, "r1", "--json")
	a.WaitErr(t, "attached to «r1»")
	w := e.attach(t, "--watch", "r1", "--json")
	w.WaitErr(t, "watching «r1»")
	before := maxSeq(w.events(t))

	code, out, errOut := e.client(t, "send", "r1", "lista")
	if code != 0 {
		t.Fatalf("send: %d\n%s%s", code, out, errOut)
	}
	a.waitEvent(t, "the permission prompt", func(ev event) bool { return permissionAsked(ev, s.ID) })

	// The connection drops in the middle of the turn (SIGUSR1) and the
	// client is frozen before it can reconnect, while the permission is
	// granted and the turn ends.
	a.Signal(t, syscall.SIGUSR1)
	a.WaitErr(t, "dropping the connection (SIGUSR1)")
	a.Signal(t, syscall.SIGSTOP)
	if code, out, errOut := e.client(t, "permission", "r1", "allow"); code != 0 {
		t.Fatalf("allow: %d\n%s%s", code, out, errOut)
	}
	w.waitEvent(t, "the end of the turn", func(ev event) bool { return turnFinished(ev, s.ID) })
	a.Signal(t, syscall.SIGCONT)

	a.WaitErr(t, "reconnected to the engine over the local socket; resync from seq")
	a.WaitErr(t, "resync complete")
	a.waitEvent(t, "the end of the turn", func(ev event) bool { return turnFinished(ev, s.ID) })
	// KoeWire's attach reconnects at once, often before the turn goes on: what
	// it missed comes by resync, the rest live, and each frame once.
	m := replayedRE.FindStringSubmatch(a.Err.String())
	if m == nil {
		t.Fatalf("no resync line:\n%s", a.Err.String())
	}
	t.Logf("resync replayed %s events", m[1])
	done := a.waitEvent(t, "resync_complete", func(ev event) bool { return ev.Type == string(koewire.TypeResyncComplete) })
	if done.Message["gap"] != false {
		t.Fatalf("resync_complete %v, want no gap", done.Message)
	}
	time.Sleep(300 * time.Millisecond)

	// A has every sequenced frame W saw since the prompt, once each.
	count := map[uint64]int{}
	for _, ev := range a.events(t) {
		if ev.Seq != nil {
			count[*ev.Seq]++
		}
	}
	for seq, n := range count {
		if n != 1 {
			t.Errorf("seq %d came %d times", seq, n)
		}
	}
	ref := sequenced(w.events(t), before, s.ID)
	if len(ref) == 0 {
		t.Fatal("the watcher saw no sequenced frame")
	}
	for _, ev := range ref {
		if count[*ev.Seq] != 1 {
			t.Errorf("A lacks %s", seqKey(ev))
		}
	}
	if !has(a.events(t), s.ID, permissionAnswered) {
		t.Error("A lacks the permission's outcome")
	}
	if t.Failed() {
		t.Fatalf("A:\n%s\nstderr:\n%s", a.Out.String(), a.Err.String())
	}

	// The new connection works: it watches the session again and the next
	// turn arrives live.
	turn := clientJSON[client.Turn](t, e, "send", "r1", "otra vez", "--wait")
	if turn.Outcome != client.OutcomeFinished {
		t.Fatalf("turn %+v", turn)
	}
	a.waitEvent(t, "the second turn", func(ev event) bool {
		return turnFinished(ev, s.ID) && ev.Seq != nil && *ev.Seq > maxSeq(ref)
	})
	a.leave(t, "\x03")
	w.leave(t, "\x03")
}
