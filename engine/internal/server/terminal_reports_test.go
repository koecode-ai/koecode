// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
)

// focusOn is DECSET 1004, focus reports. The terminal's dump carries it
// whenever the program turned it on, so every subscribe and every repaint
// of a viewer sets it again on the client's emulator.
const focusOn = "\x1b[?1004h"

// emulator answers like the terminal emulator of a client: SwiftTerm, on
// every DECSET 1004 it parses, reports at once whether its view has the focus
// (CSI I or CSI O), without anybody typing.
type emulator struct {
	c        *termClient
	id, slot string
	// focus is the report it sends: CSI I with the view in front, CSI O
	// with it behind.
	focus string
}

// show feeds what the client's view would paint (a subscribe's buffer or a
// terminal.out) and sends the reports the emulator answers it with.
func (e emulator) show(t *testing.T, data []byte) {
	t.Helper()
	for range bytes.Count(data, []byte(focusOn)) {
		typeIn(t, e.c.KoeWire, e.id, e.slot, e.focus)
	}
}

// Two devices on one terminal. The size is the device's the user is using
// and does not move by itself (protocol.md, «Terminals: open on one device»): a
// device that opens the terminal drives it, and the other one keeps
// watching at that size until the user types or clicks in it. What a
// device's terminal answers by itself (here the focus report SwiftTerm
// sends when the engine's dump turns focus reports on again) is not the user
// typing: it reaches the program and takes nothing. If it took the size, two
// devices watching would bounce it between them, every bounce a full redraw of
// the agent's screen.
func TestTerminalReportsDoNotTakeTheSize(t *testing.T) {
	f := newTerminalFixture(t)
	mac := f.termClientFor(t)
	id := f.terminalSession(t, mac)
	ipad := f.termClientFor(t)
	macTerm := emulator{c: mac, id: id, slot: "shell", focus: "\x1b[O"}
	ipadTerm := emulator{c: ipad, id: id, slot: "shell", focus: "\x1b[I"}

	// The Mac shows the shell; a program turns focus reports on (as Claude
	// Code does) and then reads its input.
	macTerm.show(t, subscribeTerminal(t, mac, id, "shell", 160, 48, false).Buffer)
	expectDriver(t, mac, id, "shell", mac.id, 160, 48)
	typeIn(t, mac.KoeWire, id, "shell", testshell.Line(`printf '\033[?1004h'; exec cat >/dev/null`, `Write-Host -NoNewline "$([char]27)[?1004h"; $null = [Console]::In.ReadToEnd()`)+"\r")
	outputUntil(t, mac, id, "shell", focusOn)
	macTerm.show(t, []byte(focusOn))
	waitShellSize(t, f, id, 160, 48)

	// The user opens the terminal on the iPad: it drives.
	ipadTerm.show(t, subscribeTerminal(t, ipad, id, "shell", 50, 30, true).Buffer)
	expectDriver(t, mac, id, "shell", ipad.id, 50, 30)
	waitShellSize(t, f, id, 50, 30)

	// The Mac subscribes again, as after a reconnection (a repaint is the
	// same dump): its terminal answers the dump's DECSET 1004.
	sub := subscribeTerminal(t, mac, id, "shell", 160, 48, false)
	if !bytes.Contains(sub.Buffer, []byte(focusOn)) {
		t.Fatalf("the dump does not turn focus reports on: %q", sub.Buffer)
	}
	if sub.DriverClientID == nil || *sub.DriverClientID != ipad.id || sub.Cols != 50 || sub.Rows != 30 {
		t.Errorf("terminal.subscribe answered driver %v at %d×%d, want %s at 50×30 (the PTY's)",
			deref(sub.DriverClientID), sub.Cols, sub.Rows, ipad.id)
	}
	macTerm.show(t, sub.Buffer)
	ipadTerm.show(t, sub.Buffer)
	keepsDriver(t, ipad, ipad.id, 50, 30, 500*time.Millisecond)
	if c, r := shellSize(t, f, id); c != 50 || r != 30 {
		t.Fatalf("the Mac's terminal answering its dump took the PTY to %d×%d", c, r)
	}

	// The loop: both devices get dump after dump (subscribes, repaints),
	// and both terminals answer every one. The size stays the iPad's.
	for range 5 {
		macTerm.show(t, subscribeTerminal(t, mac, id, "shell", 160, 48, false).Buffer)
		ipadTerm.show(t, subscribeTerminal(t, ipad, id, "shell", 50, 30, false).Buffer)
	}
	keepsDriver(t, mac, ipad.id, 50, 30, 500*time.Millisecond)
	if c, r := shellSize(t, f, id); c != 50 || r != 30 {
		t.Fatalf("the size bounced to %d×%d", c, r)
	}

	// The user types on the Mac: that takes it, at the Mac's size.
	typeIn(t, mac.KoeWire, id, "shell", "x")
	expectDriver(t, ipad, id, "shell", mac.id, 160, 48)
	waitShellSize(t, f, id, 160, 48)
}

// keepsDriver fails if c is told, within d, of a driver or a size other
// than driver at cols × rows.
func keepsDriver(t *testing.T, c *termClient, driver string, cols, rows int64, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for {
		fr, err := c.next(ctx)
		if err != nil {
			return
		}
		if m, ok := fr.Msg.(*koewire.TerminalDriver); ok && (deref(m.DriverClientID) != driver || m.Cols != cols || m.Rows != rows) {
			t.Fatalf("the size moved by itself: terminal.driver %s at %d×%d, want %s at %d×%d",
				deref(m.DriverClientID), m.Cols, m.Rows, driver, cols, rows)
		}
	}
}

func deref(s *string) string {
	if s == nil {
		return "<none>"
	}
	return *s
}

// swiftTermAnswers is what the Mac's terminal (SwiftTerm) sends by itself
// while Claude Code starts, one frame per answer, as the app sends them: the
// focus report of the dump's DECSET 1004, then its answers to Claude Code's
// first queries (XTVERSION, the kitty keyboard flags, its program status,
// DA1) and to the ones Claude Code asks once it knows the terminal (DECRQM
// 2026, the cell size in pixels with CSI 16 t, DECRQM 1016, DA1).
var swiftTermAnswers = []string{
	"\x1b[O",
	"\x1bP>|SwiftTerm+1216365082d9:\x1b\\",
	"\x1b[?0u",
	"\x1b]7501;?\x07",
	"\x1b[?65;4;1;2;6;21;22;17;28c",
	"\x1b[?2026;2$y",
	"\x1b[6;32;16t",
	"\x1b[?1016;2$y",
	"\x1b[?65;4;1;2;6;21;22;17;28c",
}

// The Mac shows every running session's agent terminal, and its terminal
// answers the agent's queries at start without anybody typing. None of that
// holds the session's input as typing, not even the answer to CSI 16 t (CSI
// 6;h;w t), which looks like a key. A key typed into the terminal still holds
// it.
func TestTerminalAnswersDoNotHoldTheSessionInput(t *testing.T) {
	f := newTerminalFixture(t)
	mac := f.termClientFor(t)
	id := f.terminalSession(t, mac)
	ctx := testutil.Context(t, 20*time.Second)
	if _, err := f.m.WaitInput(ctx, id, func(h session.InputHolds) bool { return !h.Has(session.HoldStarting) }); err != nil {
		t.Fatalf("the session did not start: %v", err)
	}
	subscribeTerminal(t, mac, id, "agent", 160, 48, false)
	for _, a := range swiftTermAnswers {
		typeIn(t, mac.KoeWire, id, "agent", a)
	}
	// A call after them: the frames of one connection are taken in order.
	subscribeTerminal(t, mac, id, "shell", 160, 48, false)
	if h := f.m.CanTakeInput(id); h.Has(session.HoldTyping) {
		t.Fatalf("the terminal's answers hold the session's input as typing: %v", h)
	}

	// Without the focus report the session would join Escape to the
	// opening bracket and wait for the rest of a CSI instead of typing.
	typeIn(t, mac.KoeWire, id, "agent", "\x1b")
	typeIn(t, mac.KoeWire, id, "agent", "\x1b[I")
	typeIn(t, mac.KoeWire, id, "agent", "[")
	if _, err := f.m.WaitInput(ctx, id, func(h session.InputHolds) bool { return h.Has(session.HoldTyping) }); err != nil {
		t.Fatalf("a key typed into the terminal does not hold the session's input: %v", err)
	}
}
