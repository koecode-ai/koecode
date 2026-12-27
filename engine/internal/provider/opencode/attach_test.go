// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode_test

// The agent terminal of an OpenCode session, OpenCode's terminal client
// joined to the server on demand, through the engine's session API with the
// fake server and the fake TUI (`fakeopencode --server`).

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/testutil/termtest"
	"koecode.ai/engine/internal/wire/koewire"
)

// ended reports whether t ends within d.
func ended(t *term.Terminal, d time.Duration) bool {
	select {
	case <-t.Done():
		return true
	case <-time.After(d):
		return false
	}
}

// serverRuns tells whether owner's server runs: its slot has a process
// group (the server is piped, so Host.Get does not see it).
func serverRuns(h *host.Host, owner host.Owner) bool {
	for _, g := range h.Processes() {
		if g.Owner != nil && *g.Owner == owner && g.Slot == opencode.ServerSlot {
			return true
		}
	}
	return false
}

// The first viewer starts OpenCode's terminal client on the
// session's server and OpenCode session, a second one shares it (dump and
// size as any terminal), a prompt typed in it reaches the session with the
// provenance of the device that typed it, and it stops when the last
// viewer leaves while the session and its server go on.
func TestAttachOnDemand(t *testing.T) {
	attachLog := filepath.Join(t.TempDir(), "attach.jsonl")
	r := newEngineRig(t, "", script.EnvAttachLog+"="+attachLog, script.EnvEchoPrompts+"=1")
	ctx := testutil.Context(t, 30*time.Second)
	id := r.create(t, ctx)
	rec, _ := r.m.Store().Session(id)
	owner := host.SessionOwner(id)

	if got := r.m.Host().Get(owner, string(term.SlotAgent)); got != nil {
		t.Fatal("the agent terminal runs before anybody watches it")
	}
	tm, err := r.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	a, dump, err := tm.Subscribe(term.SubscribeOptions{ID: "mac", Cols: 100, Rows: 30, Drive: true})
	if err != nil {
		t.Fatal(err)
	}
	banner := "fakeopencode: session " + rec.AgentSessionID + " in " + r.cwd
	termtest.ViewerOutput(t, a, dump, banner)
	starts := script.ReadAttachLog(t, attachLog)
	if len(starts) != 1 || !strings.HasPrefix(starts[0].URL, "http://127.0.0.1:") || starts[0].Session != rec.AgentSessionID ||
		starts[0].Dir != r.cwd || !starts[0].Password {
		t.Fatalf("attach starts %+v", starts)
	}

	// A second viewer gets the same terminal, its dump and its size.
	tm2, err := r.m.Terminal(id, term.SlotAgent)
	if err != nil || tm2 != tm {
		t.Fatalf("second Terminal: %v %v (same %v)", tm2, err, tm2 == tm)
	}
	b, dump2, err := tm.Subscribe(term.SubscribeOptions{ID: "ipad", Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dump2), banner) {
		t.Errorf("the second viewer's dump lacks the TUI: %q", dump2)
	}
	if cols, rows := tm.Size(); cols != 100 || rows != 30 {
		t.Errorf("size %dx%d, want the driver's 100x30", cols, rows)
	}

	// What the iPad types in the TUI is the iPad's prompt.
	const typed = "hola desde la TUI"
	r.m.TerminalInput(id, term.SlotAgent, provenance.Device("ipad-1", "iPad"), []byte(typed+"\r"))
	if n := r.m.Provenance().Len(id); n != 1 {
		t.Fatalf("provenance records %d, want the typed line", n)
	}
	if err := b.Input([]byte(typed + "\r")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for r.m.Provenance().Len(id) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the session never accepted the prompt typed in the TUI with its provenance")
		}
		time.Sleep(10 * time.Millisecond)
	}
	var posted bool
	for _, req := range script.ReadLog(t, r.log) {
		if req.Method == "POST" && req.Path == "/api/session/"+rec.AgentSessionID+"/prompt" && strings.Contains(string(req.Body), typed) {
			posted = true
		}
	}
	if !posted {
		t.Error("the TUI's prompt never reached the server")
	}
	r.wait(t, id, "idle after the TUI's prompt", idle)

	// One viewer leaves: it goes on. The last one leaves: it stops, and
	// the session and its server do not.
	a.Close()
	if ended(tm, 3*termtest.UnwatchedGrace) {
		t.Fatal("the TUI stopped while somebody watched it")
	}
	b.Close()
	if !ended(tm, 10*time.Second) {
		t.Fatal("the TUI did not stop when the last viewer left")
	}
	if !serverRuns(r.m.Host(), owner) {
		t.Fatal("the server stopped with the TUI")
	}
	if s, _ := r.m.Session(id); s.Status != koewire.SessionStatusRunning {
		t.Fatalf("session %v after the TUI stopped", s.Status)
	}
	r.prompt(t, ctx, id, "sigue por API", "m-api")
	r.wait(t, id, "idle after a prompt by API", idle)

	// The next viewer starts it again.
	tm3, err := r.m.Terminal(id, term.SlotAgent)
	if err != nil || tm3 == tm {
		t.Fatalf("Terminal after the stop: %v (same %v)", err, tm3 == tm)
	}
	c, dump3, err := tm3.Subscribe(term.SubscribeOptions{ID: "mac"})
	if err != nil {
		t.Fatal(err)
	}
	termtest.ViewerOutput(t, c, dump3, banner)
	if n := len(script.ReadAttachLog(t, attachLog)); n != 2 {
		t.Errorf("attach started %d times, want 2", n)
	}
	c.Close()
	if !ended(tm3, 10*time.Second) {
		t.Fatal("the TUI did not stop when its viewer left")
	}
}

// A terminal the engine started for a viewer that never subscribed stops
// too.
func TestAttachWithoutViewerStops(t *testing.T) {
	r := newEngineRig(t, "")
	ctx := testutil.Context(t, 30*time.Second)
	id := r.create(t, ctx)
	tm, err := r.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	if !ended(tm, 10*time.Second) {
		t.Fatal("the unwatched TUI never stopped")
	}
}

// A TUI that falls while watched is started once more; when it
// falls again the terminal shows the error and stays, and the session goes
// on through its API.
func TestAttachRelaunchesOnce(t *testing.T) {
	t.Run("once", func(t *testing.T) {
		attachLog := filepath.Join(t.TempDir(), "attach.jsonl")
		r := newEngineRig(t, "", script.EnvAttachLog+"="+attachLog, script.EnvAttachCrash+"=1")
		ctx := testutil.Context(t, 30*time.Second)
		id := r.create(t, ctx)
		tm, err := r.m.Terminal(id, term.SlotAgent)
		if err != nil {
			t.Fatal(err)
		}
		v, dump, err := tm.Subscribe(term.SubscribeOptions{ID: "mac"})
		if err != nil {
			t.Fatal(err)
		}
		defer v.Close()
		termtest.ViewerOutput(t, v, dump, "fakeopencode: session")
		if n := len(script.ReadAttachLog(t, attachLog)); n != 2 {
			t.Errorf("attach started %d times, want 2", n)
		}
	})

	t.Run("twice", func(t *testing.T) {
		attachLog := filepath.Join(t.TempDir(), "attach.jsonl")
		r := newEngineRig(t, "", script.EnvAttachLog+"="+attachLog, script.EnvAttachCrash+"=5")
		ctx := testutil.Context(t, 30*time.Second)
		id := r.create(t, ctx)
		tm, err := r.m.Terminal(id, term.SlotAgent)
		if err != nil {
			t.Fatal(err)
		}
		v, dump, err := tm.Subscribe(term.SubscribeOptions{ID: "mac", Drive: true})
		if err != nil {
			t.Fatal(err)
		}
		defer v.Close()
		termtest.ViewerOutput(t, v, dump, "The OpenCode terminal closed twice")
		if n := len(script.ReadAttachLog(t, attachLog)); n != 2 {
			t.Errorf("attach started %d times, want 2", n)
		}
		// What is typed then is swallowed: not echoed, and a Ctrl+C does
		// not end the terminal (sent apart: it would flush the echo).
		const typed = "tecleado tras el error"
		for _, in := range []string{typed + "\r", "\x03"} {
			if err := v.Input([]byte(in)); err != nil {
				t.Fatal(err)
			}
			if ended(tm, 3*termtest.UnwatchedGrace) {
				t.Fatalf("the terminal with the error ended while watched, after %q", in)
			}
		}
		w, screen, err := tm.Subscribe(term.SubscribeOptions{ID: "ipad"})
		if err != nil {
			t.Fatal(err)
		}
		w.Close()
		if strings.Contains(string(screen), typed) || strings.Contains(string(screen), "^C") || !strings.Contains(string(screen), "closed twice") {
			t.Fatalf("the terminal shows %q", screen)
		}
		r.prompt(t, ctx, id, "sigue por API", "m-api")
		if s, _ := r.m.Session(id); s.Status != koewire.SessionStatusRunning {
			t.Fatalf("session %v", s.Status)
		}
	})
}
