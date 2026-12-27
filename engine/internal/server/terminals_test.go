// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// Terminals over KoeWire: every client watches alongside the others and the
// driver's size applies (terminal.driver tells who drives), and a client
// that falls behind repaints instead of being cut off.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// newTerminalFixture is a dispatch fixture whose shell slot is a login shell
// with an empty profile and a plain prompt (testshell.Env): PowerShell on
// Windows, so each command line the tests type there is the one of its
// system (testshell.Line).
func newTerminalFixture(t *testing.T) *dispatchFixture {
	t.Helper()
	shellHome := t.TempDir()
	for _, rc := range []string{".zshrc", ".zprofile", ".bashrc", ".bash_profile", ".profile"} {
		if err := os.WriteFile(filepath.Join(shellHome, rc), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.ShellEnv = append(testshell.Env(shellHome), "TERM=xterm-256color")
	})
}

// termClient is a local KoeWire client and the client_id of its welcome. The
// frames that came before the answer to one of its calls are kept for its
// next reads (next).
type termClient struct {
	*testclient.KoeWire
	id      string
	pending []koewire.Frame
}

// termClientFor dials and connects a KoeWire client.
func (f *dispatchFixture) termClientFor(t *testing.T) *termClient {
	t.Helper()
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	return &termClient{KoeWire: c, id: c.Welcome.ClientID}
}

// next is the client's next frame: a kept one first.
func (c *termClient) next(ctx context.Context) (koewire.Frame, error) {
	if len(c.pending) > 0 {
		f := c.pending[0]
		c.pending = c.pending[1:]
		return f, nil
	}
	f, _, err := c.Frame(ctx)
	return f, err
}

// do calls method and returns its answer, keeping the frames before it.
func (c *termClient) do(t *testing.T, method string, params any) *koewire.RPCResult {
	t.Helper()
	res, before := c.CallKeep(method, params)
	c.pending = append(c.pending, before...)
	return res
}

// mustDo is do that fails the test when the call fails.
func (c *termClient) mustDo(t *testing.T, method string, params any) *koewire.RPCResult {
	t.Helper()
	res := c.do(t, method, params)
	if res.Error != nil {
		t.Fatalf("%s: %+v", method, res.Error)
	}
	return res
}

// sendCall sends a call without waiting for its answer.
func sendCall(t *testing.T, c *testclient.KoeWire, id, method string, params any) {
	t.Helper()
	m, ok := koewire.ToMap(params)
	if !ok {
		t.Fatalf("params %T", params)
	}
	c.SendKoeWire(&koewire.RPC{ID: id, Method: method, Params: m})
}

func subscribeTerminal(t *testing.T, c *termClient, id, slot string, cols, rows int64, drive bool) koewire.TerminalSubscribeResult {
	t.Helper()
	p := &koewire.TerminalSubscribeParams{SessionID: id, Slot: slot}
	if cols > 0 {
		p.Cols, p.Rows = ptr(cols), ptr(rows)
	}
	if drive {
		p.Drive = ptr(true)
	}
	res, err := koewire.RPCTerminalSubscribe.ParseResult(c.do(t, koewire.MethodTerminalSubscribe, p))
	if err != nil {
		t.Fatalf("terminal.subscribe %s: %v", slot, err)
	}
	return *res
}

func typeIn(t *testing.T, c *testclient.KoeWire, id, slot, text string) {
	t.Helper()
	c.SendKoeWire(&koewire.TerminalIn{SessionID: id, Slot: slot, Data: []byte(text)})
}

// outputUntil reads the terminal's output on c until it contains want. It
// fails if the client loses the terminal first.
func outputUntil(t *testing.T, c *termClient, id, slot, want string) {
	t.Helper()
	ctx := testutil.Context(t, 20*time.Second)
	var out bytes.Buffer
	for !strings.Contains(out.String(), want) {
		fr, err := c.next(ctx)
		if err != nil {
			t.Fatalf("waiting for %q in the %s terminal: %v; got %q", want, slot, err, out.String())
		}
		switch m := fr.Msg.(type) {
		case *koewire.TerminalOut:
			if m.SessionID == id && m.Slot == slot {
				if fr.Seq != nil {
					t.Errorf("terminal.out carries seq %d", *fr.Seq)
				}
				out.Write(m.Data)
			}
		case *koewire.TerminalClosed:
			t.Fatalf("lost the %s terminal (%s) while waiting for %q", m.Slot, m.Reason, want)
		}
	}
}

func expectDriver(t *testing.T, c *termClient, id, slot, driver string, cols, rows int64) {
	t.Helper()
	ctx := testutil.Context(t, 10*time.Second)
	for {
		fr, err := c.next(ctx)
		if err != nil {
			t.Fatalf("waiting for terminal.driver %s %d×%d: %v", driver, cols, rows, err)
		}
		if m, ok := fr.Msg.(*koewire.TerminalDriver); ok {
			got := ""
			if m.DriverClientID != nil {
				got = *m.DriverClientID
			}
			if m.SessionID == id && m.Slot == slot && got == driver && m.Cols == cols && m.Rows == rows {
				return
			}
		}
	}
}

// quietKoeWire fails if c receives a T within d.
func quietKoeWire[T any](t *testing.T, c *termClient, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for {
		fr, err := c.next(ctx)
		if err != nil {
			return
		}
		if _, ok := any(fr.Msg).(*T); ok {
			t.Fatalf("unexpected %s %+v", fr.Type, fr.Msg)
		}
	}
}

func shellSize(t *testing.T, f *dispatchFixture, id string) (uint16, uint16) {
	t.Helper()
	sh, err := f.m.Terminal(id, term.SlotShell)
	if err != nil {
		t.Fatalf("no shell: %v", err)
	}
	return sh.Size()
}

func waitShellSize(t *testing.T, f *dispatchFixture, id string, cols, rows uint16) {
	t.Helper()
	testutil.Eventually(t, "the shell's new size", 5*time.Second, func() bool {
		c, r := shellSize(t, f, id)
		return c == cols && r == rows
	})
}

// terminalSession is a new session of a new project, made by c.
func (f *dispatchFixture) terminalSession(t *testing.T, c *termClient) string {
	t.Helper()
	return f.createSessionKoeWire(t, c.KoeWire, koewireCreateProject(t, c.KoeWire, f.cwd))
}

func TestTerminalMultiViewer(t *testing.T) {
	f := newTerminalFixture(t)
	a := f.termClientFor(t)
	id := f.terminalSession(t, a)
	b := f.termClientFor(t)

	// A subscribes and drives; B watches at A's size.
	subscribeTerminal(t, a, id, "shell", 100, 30, true)
	expectDriver(t, a, id, "shell", a.id, 100, 30)
	waitShellSize(t, f, id, 100, 30)
	subscribeTerminal(t, b, id, "shell", 80, 24, false)
	expectDriver(t, b, id, "shell", a.id, 100, 30)
	if c, r := shellSize(t, f, id); c != 100 || r != 30 {
		t.Fatalf("a viewer's subscription resized the PTY to %dx%d", c, r)
	}

	// Both get the output of what A types.
	typeIn(t, a.KoeWire, id, "shell", "echo uno-$((1+1))\r")
	outputUntil(t, a, id, "shell", "uno-2")
	outputUntil(t, b, id, "shell", "uno-2")

	// A viewer's resize is ignored; the driver's applies and is announced.
	b.mustDo(t, koewire.MethodTerminalResize, &koewire.TerminalResizeParams{SessionID: id, Slot: "shell", Cols: 70, Rows: 20})
	a.mustDo(t, koewire.MethodTerminalResize, &koewire.TerminalResizeParams{SessionID: id, Slot: "shell", Cols: 110, Rows: 35})
	expectDriver(t, a, id, "shell", a.id, 110, 35)
	expectDriver(t, b, id, "shell", a.id, 110, 35)
	waitShellSize(t, f, id, 110, 35)

	// B asks to drive.
	b.mustDo(t, koewire.MethodTerminalDrive, &koewire.TerminalDriveParams{SessionID: id, Slot: "shell", Cols: 90, Rows: 25})
	expectDriver(t, a, id, "shell", b.id, 90, 25)
	expectDriver(t, b, id, "shell", b.id, 90, 25)
	waitShellSize(t, f, id, 90, 25)

	// Typing makes the typist the driver, at the size it last gave.
	typeIn(t, a.KoeWire, id, "shell", "echo dos-$((1+1))\r")
	expectDriver(t, b, id, "shell", a.id, 110, 35)
	outputUntil(t, b, id, "shell", "dos-2")

	// Nobody lost the terminal.
	quietKoeWire[koewire.TerminalClosed](t, a, 100*time.Millisecond)

	// B leaves and gets no more output after the answer.
	b.mustDo(t, koewire.MethodTerminalUnsubscribe, &koewire.TerminalUnsubscribeParams{SessionID: id, Slot: "shell"})
	b.pending = nil
	typeIn(t, a.KoeWire, id, "shell", "echo tres-$((1+1))\r")
	outputUntil(t, a, id, "shell", "tres-2")
	quietKoeWire[koewire.TerminalOut](t, b, 300*time.Millisecond)

	// terminal.drive without a subscription is refused.
	if res := b.do(t, koewire.MethodTerminalDrive, &koewire.TerminalDriveParams{SessionID: id, Slot: "shell", Cols: 90, Rows: 25}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeConflict {
		t.Fatalf("terminal.drive without a subscription: %+v", res)
	}

	// The agent's terminal: its scrollback.
	if agent := subscribeTerminal(t, b, id, "agent", 0, 0, false); len(agent.Buffer) == 0 {
		t.Fatal("agent terminal.subscribe without scrollback")
	}

	// An unknown slot is not found.
	if res := b.do(t, koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "process"}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Fatalf("terminal.subscribe of an unknown slot: %+v", res)
	}

	// Closing the shell ends it.
	a.mustDo(t, koewire.MethodTerminalClose, &koewire.TerminalCloseParams{SessionID: id, Slot: "shell"})
	if _, err := f.m.Terminal(id, term.SlotShell); !errors.Is(err, session.ErrNotRunning) {
		t.Fatalf("shell still running after terminal.close (%v)", err)
	}
}

// slowFloodLines is how many lines the flooding shell prints: each takes
// about 75 bytes on the terminal, so more than 10 MB in all.
const slowFloodLines = 150000

// slowFloodNotices is how many events are published while the slow client
// reads nothing: fewer than the connection's event limit.
const slowFloodNotices = 800

// A client that stops reading while its terminal prints megabytes keeps
// its connection: the terminal output it cannot take is coalesced in its
// subscription's lane and replaced by one repaint (KoeWire has no repaint
// frame: the terminal is reset, RIS, and the scrollback written again in a
// terminal.out), never dropped by the transport nor counted against its
// event limit. Every event published meanwhile reaches it in seq order,
// the output after its last repaint ends with the final output, with
// nothing lost or repeated, and the engine's queue for it stays within its
// caps. Another client of the same terminal keeps receiving all along.
func TestTerminalSlowClientKeepsItsEvents(t *testing.T) {
	f := newTerminalFixture(t)
	a := f.termClientFor(t)
	id := f.terminalSession(t, a)
	subscribeTerminal(t, a, id, "shell", 80, 24, true)

	raw, err := testclient.Dial(ctxT(t), testclient.Options{Socket: f.socket, Paused: true})
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	slow := testclient.NewKoeWire(t, raw, true)
	slow.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client: koewire.ClientInfo{Kind: koewire.ClientKindAndroid, DeviceName: "Pixel lento", AppVersion: "1.0"}})
	sendCall(t, slow, "sub", koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "shell", Cols: ptr(int64(80)), Rows: ptr(int64(24))})
	testutil.Eventually(t, "the shell's two subscribers", 5*time.Second, func() bool {
		sh, err := f.m.Terminal(id, term.SlotShell)
		return err == nil && sh.Viewers() == 2
	})
	shell, err := f.m.Terminal(id, term.SlotShell)
	if err != nil {
		t.Fatal(err)
	}
	slowID := ""
	for _, c := range f.srv.Conns() {
		if c.ID() != a.id {
			slowID = c.ID()
		}
	}
	if slowID == "" {
		t.Fatal("the slow client is not connected")
	}

	// The other client reads all along: it must get the events and the
	// final output while the slow one reads nothing.
	notice := func(i int) string { return "flood notice " + strconv.Itoa(i) + "." }
	type readResult struct {
		notices []string
		err     error
	}
	aDone := make(chan readResult, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		var r readResult
		var tail []byte
		fin := false
		for !fin || len(r.notices) < slowFloodNotices {
			fr, err := a.next(ctx)
			if err != nil {
				r.err = err
				break
			}
			switch m := fr.Msg.(type) {
			case *koewire.EngineNotice:
				r.notices = append(r.notices, m.Message.Text)
			case *koewire.TerminalOut:
				tail = append(tail, m.Data...)
				fin = fin || bytes.Contains(tail, []byte("FIN-2"))
				tail = tail[max(len(tail)-16, 0):]
			}
		}
		aDone <- r
	}()

	// The queue's bound: what waits for the slow client is its events (each well
	// under 1 KiB), its welcome and the answer to terminal.subscribe (with
	// the scrollback), and at most one terminal frame for its subscription:
	// never the terminal flood.
	maxQueued := 0
	sample := func() {
		maxQueued = max(maxQueued, f.srv.QueuedBytes(slowID))
	}
	publish := func(from, to int) {
		for i := from; i < to; i++ {
			if err := f.srv.Publish(session.Topic{Kind: session.TopicEngine}, &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed(notice(i))}); err != nil {
				t.Fatal(err)
			}
			sample()
		}
	}

	// PowerShell writes the lines as one string: one by one it takes
	// longer (40 s) than the slow client may block a write (30 s).
	dots := strings.Repeat(".", 60)
	flood := testshell.Line(
		"i=0; while [ $i -lt "+strconv.Itoa(slowFloodLines)+" ]; do echo \"línea $i "+dots+"\"; i=$((i+1)); done; echo FIN-$((1+1))",
		"-join $(foreach ($i in 0.."+strconv.Itoa(slowFloodLines-1)+") { \"línea $i "+dots+"`n\" }); echo FIN-$((1+1))")
	if err := shell.Write([]byte(flood + "\r")); err != nil {
		t.Fatal(err)
	}
	// Half the events while the shell floods, half once it is done.
	publish(0, slowFloodNotices/2)
	testutil.EventuallyEvery(t, "the shell's final output", 120*time.Second, 10*time.Millisecond, func() bool {
		sample()
		return bytes.Contains(shell.Scrollback(), []byte("FIN-2"))
	})
	publish(slowFloodNotices/2, slowFloodNotices)

	// The other client got everything without waiting for the slow one.
	select {
	case r := <-aDone:
		if r.err != nil {
			t.Fatalf("the other client: %v after %d notices", r.err, len(r.notices))
		}
		for i, n := range r.notices {
			if !strings.Contains(n, notice(i)) {
				t.Fatalf("the other client's notice %d is %q", i, n)
			}
		}
	case <-time.After(60 * time.Second):
		t.Fatal("the other client did not get its events and output while the slow one read nothing")
	}
	if len(f.srv.Conns()) != 2 {
		t.Fatal("the slow client was disconnected")
	}
	if limit := slowFloodNotices<<10 + 2*server.KoeWireMaxFrameBytes + 4<<10; maxQueued > limit {
		t.Errorf("the slow client's queue held %d bytes, more than its caps (%d)", maxQueued, limit)
	}

	raw.Resume()
	rctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	subscribed, repaints := false, 0
	var out bytes.Buffer
	var notices []string
	var lastSeq uint64
	for !strings.Contains(out.String(), "FIN-2") || len(notices) < slowFloodNotices {
		fr, _, err := slow.Frame(rctx)
		if err != nil {
			t.Fatalf("slow client: %v (closed: %v); answered %v, %d repaints, %d notices", err, raw.Err(), subscribed, repaints, len(notices))
		}
		if fr.Seq != nil {
			if *fr.Seq <= lastSeq {
				t.Fatalf("event seq %d after %d", *fr.Seq, lastSeq)
			}
			lastSeq = *fr.Seq
		}
		switch m := fr.Msg.(type) {
		case *koewire.RPCResult:
			if m.ID != "sub" {
				continue
			}
			res, err := koewire.RPCTerminalSubscribe.ParseResult(m)
			if err != nil {
				t.Fatalf("terminal.subscribe: %v", err)
			}
			subscribed = true
			out.Reset()
			out.Write(res.Buffer)
		case *koewire.EngineNotice:
			notices = append(notices, m.Message.Text)
		case *koewire.TerminalOut:
			if data, ok := bytes.CutPrefix(m.Data, []byte(koewireTerminalReset)); ok {
				repaints++
				out.Reset()
				out.Write(data)
				continue
			}
			out.Write(m.Data)
		case *koewire.Close:
			t.Fatalf("close %+v", m)
		}
	}
	if !subscribed || repaints == 0 {
		t.Fatalf("answered %v, %d repaints: the slow client did not repaint", subscribed, repaints)
	}
	for i, n := range notices {
		if !strings.Contains(n, notice(i)) {
			t.Fatalf("the slow client's notice %d is %q", i, n)
		}
	}
	// After the last repaint the lines follow one another to the end.
	lines := floodLine.FindAllSubmatch(out.Bytes(), -1)
	if len(lines) == 0 {
		t.Fatalf("no output after the last repaint: %q", out.String())
	}
	prev := -1
	for _, l := range lines {
		n, _ := strconv.Atoi(string(l[1]))
		if prev >= 0 && n != prev+1 {
			t.Fatalf("after the last repaint, line %d follows line %d", n, prev)
		}
		prev = n
	}
	if prev != slowFloodLines-1 {
		t.Fatalf("the last line after the repaint is %d, want %d", prev, slowFloodLines-1)
	}
	// Still connected.
	if res := slow.Call(koewire.MethodEnginePing, &koewire.EnginePingParams{}); res.Error != nil {
		t.Fatalf("engine.ping: %+v", res.Error)
	}
}

// floodLine is one line the flooding shell prints, with its number.
var floodLine = regexp.MustCompile(`línea (\d+) \.{60}`)

// koewireTerminalReset is what starts a repaint's terminal.out (RIS).
const koewireTerminalReset = "\x1bc"

// Both slots of a session hand the client, in terminal.subscribe's buffer,
// the dump of internal/term (Terminal.Dump: the emulator's screen
// re-serialised), not the PTY's raw bytes: one dump code for every slot
// (the process slots call the same Terminal.Subscribe).
func TestTerminalSubscribedCarriesTheDump(t *testing.T) {
	f := newTerminalFixture(t)
	c := f.termClientFor(t)
	id := f.terminalSession(t, c)

	subscribeTerminal(t, c, id, "shell", 0, 0, false)
	typeIn(t, c.KoeWire, id, "shell", testshell.Line(`printf '\033[1;31mrojo\033[0m-%s\n' $((40+2))`, `Write-Host "$([char]27)[1;31mrojo$([char]27)[0m-$(40+2)"`)+"\r")
	outputUntil(t, c, id, "shell", "-42")

	for _, slot := range []term.Slot{term.SlotShell, term.SlotAgent} {
		tm, err := f.m.Terminal(id, slot)
		if err != nil {
			t.Fatal(err)
		}
		// The terminal may still be writing (the agent starting): the
		// buffer must match the dump taken once nothing moves.
		testutil.Eventually(t, "terminal.subscribe with the "+string(slot)+" dump", 10*time.Second, func() bool {
			before := tm.Dump()
			sub := subscribeTerminal(t, c, id, string(slot), 0, 0, false)
			return len(sub.Buffer) > 0 && bytes.Equal(sub.Buffer, before) && bytes.Equal(sub.Buffer, tm.Dump())
		})
	}
	sh, _ := f.m.Terminal(id, term.SlotShell)
	if dump := sh.Dump(); !strings.Contains(regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`).ReplaceAllString(string(dump), ""), "rojo-42") {
		t.Fatalf("the shell dump lacks the output: %q", dump)
	}
}

// startStubborn has the shell start a program that outlives the
// terminal's hangup, so that closing the shell waits for the kill at the
// end of its grace: on Unix in the background, ignoring SIGHUP and
// SIGTERM; on Windows in a console of its own (Start-Process), which the
// hangup (CTRL_CLOSE_EVENT to the processes of the shell's console) does
// not reach, in the shell's job all the same. It returns once the program
// runs.
func startStubborn(t *testing.T, c *termClient, id string) {
	t.Helper()
	dir := t.TempDir()
	pid := filepath.Join(dir, "pid")
	exe := fakecli.Write(t, filepath.Join(dir, "stubborn"), fakecli.Spec{IgnoreStop: true, Pid: pid, HoldMS: int(time.Hour / time.Millisecond)})
	typeIn(t, c.KoeWire, id, "shell", testshell.Line("'"+exe+"' &", "Start-Process -WindowStyle Hidden '"+exe+"'")+"\r")
	testutil.Eventually(t, "the stubborn program running", 20*time.Second, func() bool {
		b, err := os.ReadFile(pid)
		return err == nil && bytes.HasSuffix(b, []byte("\n"))
	})
}

// TestTerminalReopenedRightAfterClose: a shell reopened right after
// terminal.close, before the old one is gone (a program it started outlives
// the hangup, so closing it waits for the kill), is a new shell: the calls
// after the close wait for it, in order.
func TestTerminalReopenedRightAfterClose(t *testing.T) {
	f := newTerminalFixture(t)
	a := f.termClientFor(t)
	id := f.terminalSession(t, a)
	subscribeTerminal(t, a, id, "shell", 100, 30, false)
	startStubborn(t, a, id)
	old, err := f.m.Terminal(id, term.SlotShell)
	if err != nil {
		t.Fatal(err)
	}

	// Close, reopen and type, without waiting.
	sendCall(t, a.KoeWire, "close", koewire.MethodTerminalClose, &koewire.TerminalCloseParams{SessionID: id, Slot: "shell"})
	sendCall(t, a.KoeWire, "reopen", koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "shell", Cols: ptr(int64(100)), Rows: ptr(int64(30))})
	typeIn(t, a.KoeWire, id, "shell", "echo new-$((2+2))\r")
	closed := false
	for reopened := false; !reopened; {
		m, _ := testclient.ExpectKoeWire[koewire.RPCResult](t, a.KoeWire, func(m *koewire.RPCResult) bool { return m.ID == "close" || m.ID == "reopen" })
		if m.Error != nil {
			t.Fatalf("%s: %+v", m.ID, m.Error)
		}
		switch m.ID {
		case "close":
			closed = true
		case "reopen":
			if !closed {
				t.Fatal("terminal.subscribe answered before terminal.close")
			}
			reopened = true
		}
	}
	outputUntil(t, a, id, "shell", "new-4")
	if now, err := f.m.Terminal(id, term.SlotShell); err != nil || now == old {
		t.Fatalf("the shell is the old one (%v)", err)
	}
}

// TestTerminalCloseDoesNotHoldTheReader: closing a shell whose program
// outlives the hangup (startStubborn) takes the whole grace period, and the connection
// keeps reading meanwhile: a call sent after terminal.close is answered at
// once, and the shell still ends.
func TestTerminalCloseDoesNotHoldTheReader(t *testing.T) {
	f := newTerminalFixture(t)
	a := f.termClientFor(t)
	id := f.terminalSession(t, a)
	subscribeTerminal(t, a, id, "shell", 100, 30, false)
	startStubborn(t, a, id)
	old, err := f.m.Terminal(id, term.SlotShell)
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	sendCall(t, a.KoeWire, "close", koewire.MethodTerminalClose, &koewire.TerminalCloseParams{SessionID: id, Slot: "shell"})
	sendCall(t, a.KoeWire, "ping", koewire.MethodEnginePing, &koewire.EnginePingParams{})
	for answered := 0; answered < 2; answered++ {
		m, _ := testclient.ExpectKoeWire[koewire.RPCResult](t, a.KoeWire, func(m *koewire.RPCResult) bool { return m.ID == "close" || m.ID == "ping" })
		if m.Error != nil {
			t.Fatalf("%s: %+v", m.ID, m.Error)
		}
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("the answers took %v: the reader waited for the shell to end", took)
	}
	if old.Ended() {
		t.Fatal("the shell ended at once: the test does not exercise a slow close")
	}
	select {
	case <-old.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the closed shell never ended")
	}
}

// expectOpenOn reads c's frames until terminal.driver says the terminal is
// open on the connection openID (empty: none or away) of a device named
// name (empty: open on no device).
func expectOpenOn(t *testing.T, c *termClient, id, slot, name, openID string) {
	t.Helper()
	ctx := testutil.Context(t, 10*time.Second)
	for {
		fr, err := c.next(ctx)
		if err != nil {
			t.Fatalf("waiting for terminal.driver open on %q (%q): %v", name, openID, err)
		}
		m, ok := fr.Msg.(*koewire.TerminalDriver)
		if !ok || m.SessionID != id || m.Slot != slot {
			continue
		}
		gotName, gotID := "", ""
		if m.OpenOn != nil {
			gotName = m.OpenOn.DeviceName
		}
		if m.OpenOnClientID != nil {
			gotID = *m.OpenOnClientID
		}
		if gotName == name && gotID == openID {
			return
		}
	}
}

// A session's terminal is open on one device at a time:
// a second subscriber that opens it takes it, and the first one hears on
// which device it is open now; a
// command-line client that goes, with no device to come back, leaves it
// open on no device; another session's terminal is not affected.
func TestTerminalOpenOnOneDevice(t *testing.T) {
	f := newTerminalFixture(t)
	a := f.termClientFor(t)
	id := f.terminalSession(t, a)
	other := f.terminalSession(t, a)
	b := f.termClientFor(t)

	// A opens the first session's shell; its answer says so.
	res := subscribeTerminal(t, a, id, "shell", 100, 30, true)
	if res.OpenOn == nil || res.OpenOn.DeviceName != "Pixel de prueba" || res.OpenOnClientID == nil || *res.OpenOnClientID != a.id {
		t.Fatalf("A's subscription with drive: open on %+v (%v)", res.OpenOn, res.OpenOnClientID)
	}
	// B opens the other session's shell, and watches A's without drive:
	// a subscription without drive opens nothing.
	subscribeTerminal(t, b, other, "shell", 80, 24, true)
	res = subscribeTerminal(t, b, id, "shell", 80, 24, false)
	if res.OpenOnClientID == nil || *res.OpenOnClientID != a.id {
		t.Fatalf("B's subscription without drive: open on %v, want A", res.OpenOnClientID)
	}

	// B opens A's terminal: A hears it is open on B now.
	b.mustDo(t, koewire.MethodTerminalDrive, &koewire.TerminalDriveParams{SessionID: id, Slot: "shell", Cols: 80, Rows: 24})
	expectOpenOn(t, a, id, "shell", "Pixel de prueba", b.id)
	waitShellSize(t, f, id, 80, 24)
	// The other session's terminal stays where it was.
	if sh, err := f.m.Terminal(other, term.SlotShell); err != nil {
		t.Fatal(err)
	} else if _, open := sh.OpenOn(); open != b.id {
		t.Fatalf("the other session's shell is open on %q, want B", open)
	}

	// A takes it back, then its connection goes: A is a command-line
	// client, whose connection is all it is, so B hears the terminal is
	// open on no device.
	a.mustDo(t, koewire.MethodTerminalDrive, &koewire.TerminalDriveParams{SessionID: id, Slot: "shell", Cols: 100, Rows: 30})
	expectOpenOn(t, b, id, "shell", "Pixel de prueba", a.id)
	a.Close()
	expectOpenOn(t, b, id, "shell", "", "")
	waitShellSize(t, f, id, 100, 30)
}

// A paired device that reconnects before the engine notices its old
// connection went keeps its terminal: its open view subscribes again with
// resume and the terminal is open on the new connection at once, so the
// device never sees it «open on» itself; the old connection going later
// changes nothing, and the device going leaves it open there, away.
func TestATerminalStaysWithItsDeviceAcrossConnections(t *testing.T) {
	f := newTerminalFixture(t)
	mac := f.termClientFor(t)
	id := f.terminalSession(t, mac)
	cert, _ := pairedCert(t, f.fixture, "iPhone")
	phone := func() *termClient {
		c := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
		return &termClient{KoeWire: c, id: c.Welcome.ClientID}
	}

	old := phone()
	subscribeTerminal(t, old, id, "shell", 50, 20, true)
	if res := subscribeTerminal(t, mac, id, "shell", 100, 30, false); res.OpenOnClientID == nil || *res.OpenOnClientID != old.id {
		t.Fatalf("the Mac's subscription: open on %v, want the phone's first connection", res.OpenOnClientID)
	}

	// The phone's new connection, with the old one still open.
	newer := phone()
	res, err := koewire.RPCTerminalSubscribe.ParseResult(newer.do(t, koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{
		SessionID: id, Slot: "shell", Cols: ptr(int64(50)), Rows: ptr(int64(21)), Resume: ptr(true)}))
	if err != nil {
		t.Fatal(err)
	}
	if res.OpenOnClientID == nil || *res.OpenOnClientID != newer.id || res.DriverClientID == nil || *res.DriverClientID != newer.id {
		t.Fatalf("the phone's new connection: open on %v, driven by %v, want it", res.OpenOnClientID, res.DriverClientID)
	}
	expectOpenOn(t, mac, id, "shell", "Pixel de prueba", newer.id)
	waitShellSize(t, f, id, 50, 21)

	old.Close()
	sh, err := f.m.Terminal(id, term.SlotShell)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the old connection's viewer to go", func() bool { return sh.Viewers() == 2 })
	if _, open := sh.OpenOn(); open != newer.id {
		t.Fatalf("after the old connection went the terminal is open on %q, want the new one", open)
	}

	// The phone goes: the terminal stays open on it, away, at its size.
	newer.Close()
	expectOpenOn(t, mac, id, "shell", "Pixel de prueba", "")
	waitShellSize(t, f, id, 50, 21)
}

// A device whose pairing is revoked can never come back: a terminal open on
// it is open on no device then, whether the device was connected or away,
// and also for a client that subscribes only later.
func TestARevokedDeviceLetsItsTerminalGo(t *testing.T) {
	f := newTerminalFixture(t)
	mac := f.termClientFor(t)
	id := f.terminalSession(t, mac)
	other := f.terminalSession(t, mac)
	cert, devID := pairedCert(t, f.fixture, "iPhone")
	phone := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
	ph := &termClient{KoeWire: phone, id: phone.Welcome.ClientID}

	// Connected: the phone has the first shell open, the Mac watches it.
	subscribeTerminal(t, ph, id, "shell", 50, 20, true)
	subscribeTerminal(t, mac, id, "shell", 100, 30, false)
	// Away: the phone had the other shell open and closed its view; nobody
	// watches that one when the phone is revoked.
	subscribeTerminal(t, ph, other, "shell", 50, 20, true)
	ph.mustDo(t, koewire.MethodTerminalUnsubscribe, &koewire.TerminalUnsubscribeParams{SessionID: other, Slot: "shell"})

	if _, ok, err := f.srv.RevokeDevice(devID); err != nil || !ok {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	expectOpenOn(t, mac, id, "shell", "", "")
	if res := subscribeTerminal(t, mac, other, "shell", 100, 30, false); res.OpenOn != nil || res.OpenOnClientID != nil {
		t.Fatalf("the other shell after the revoke: open on %+v (%v), want no device", res.OpenOn, res.OpenOnClientID)
	}
}

// agentOpenOn is the device the session's agent terminal is open on, as the
// session says it (Session.agent_terminal_open_on), "" for none.
func agentOpenOn(f *dispatchFixture, id string) string {
	if s, ok := f.m.Session(id); ok && s.AgentTerminalOpenOn != nil {
		return *s.AgentTerminalOpenOn
	}
	return ""
}

// The engine says whose a terminal is without ambiguity: each connection
// learns its device (welcome.terminal_device), every terminal.driver names
// the device it is open on (open_on_device), and a session says whose its
// agent terminal is (Session.agent_terminal_open_on). The Terminal button
// takes it, the Chat button of the device that has it releases it (and
// only that one's), and where it is open outlives the agent's terminal: a
// session started again opens it on the same device.
func TestTheEngineSaysWhoseTheTerminalIs(t *testing.T) {
	f := newTerminalFixture(t)
	mac := f.termClientFor(t)
	id := f.terminalSession(t, mac)
	if got := agentOpenOn(f, id); got != "" {
		t.Fatalf("a session a command-line client created is open on %q, want no device", got)
	}
	device := func(name string) (*termClient, string) {
		cert, devID := pairedCert(t, f.fixture, name)
		c := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
		if c.Welcome.TerminalDevice == nil || *c.Welcome.TerminalDevice != devID {
			t.Fatalf("%s's welcome: terminal_device %v, want %q", name, c.Welcome.TerminalDevice, devID)
		}
		return &termClient{KoeWire: c, id: c.Welcome.ClientID}, devID
	}
	phone, phoneID := device("iPhone")
	ipad, _ := device("iPad")

	// The phone's Terminal button.
	if res := subscribeTerminal(t, phone, id, "agent", 50, 20, true); res.OpenOnDevice == nil || *res.OpenOnDevice != phoneID {
		t.Fatalf("the phone's take: open_on_device %v, want %q", res.OpenOnDevice, phoneID)
	}
	eventually(t, "the session to say the phone has it", func() bool { return agentOpenOn(f, id) == phoneID })
	if res := subscribeTerminal(t, ipad, id, "agent", 80, 24, false); res.OpenOnDevice == nil || *res.OpenOnDevice != phoneID {
		t.Fatalf("the iPad's view: open_on_device %v, want the phone's", res.OpenOnDevice)
	}

	// The iPad's Chat button releases nothing of the phone's.
	ipad.mustDo(t, koewire.MethodTerminalRelease, &koewire.TerminalReleaseParams{SessionID: id, Slot: "agent"})
	if got := agentOpenOn(f, id); got != phoneID {
		t.Fatalf("after the iPad's chat it is open on %q, want the phone", got)
	}

	// The phone's Chat button: open on no device, for everyone.
	phone.mustDo(t, koewire.MethodTerminalRelease, &koewire.TerminalReleaseParams{SessionID: id, Slot: "agent"})
	expectOpenOn(t, ipad, id, "agent", "", "")
	eventually(t, "the session to say nobody has it", func() bool { return agentOpenOn(f, id) == "" })

	// The phone takes it again, and the session is started again: its
	// new agent terminal is the phone's before anyone subscribes.
	phone.mustDo(t, koewire.MethodTerminalDrive, &koewire.TerminalDriveParams{SessionID: id, Slot: "agent", Cols: 50, Rows: 20})
	eventually(t, "the session to say the phone has it again", func() bool { return agentOpenOn(f, id) == phoneID })
	if res := mac.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id}); res.Error != nil {
		t.Fatalf("close: %+v", res.Error)
	}
	if got := agentOpenOn(f, id); got != phoneID {
		t.Fatalf("a closed session's agent terminal is open on %q, want the phone", got)
	}
	if res := mac.Call(koewire.MethodSessionStart, &koewire.SessionStartParams{SessionID: id}); res.Error != nil {
		t.Fatalf("start: %+v", res.Error)
	}
	waitSessionRunning(t, mac.KoeWire, id)
	if res := subscribeTerminal(t, mac, id, "agent", 100, 30, false); res.OpenOnDevice == nil || *res.OpenOnDevice != phoneID {
		t.Fatalf("the started session's agent terminal: open_on_device %v, want the phone's", res.OpenOnDevice)
	}

	// Chosen while nothing runs, the chat releases it too.
	if res := mac.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id}); res.Error != nil {
		t.Fatalf("close: %+v", res.Error)
	}
	phone.mustDo(t, koewire.MethodTerminalRelease, &koewire.TerminalReleaseParams{SessionID: id, Slot: "agent"})
	if got := agentOpenOn(f, id); got != "" {
		t.Fatalf("after the chat of a closed session it is open on %q, want no device", got)
	}
}

// The terminal is the last device's that asked for it: showing a session
// (session.open_view) asks for it when the view the device shows it in is
// the terminal, and takes it from the device that had it. That view is the
// one its user last chose there with Chat or Terminal, otherwise the
// device's own. A session a device creates is open on no device until one
// asks for it.
func TestShowingASessionAsksForItsTerminal(t *testing.T) {
	f := newTerminalFixture(t)
	device := func(name string) (*termClient, string) {
		cert, devID := pairedCert(t, f.fixture, name)
		c := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
		return &termClient{KoeWire: c, id: c.Welcome.ClientID}, devID
	}
	ipad, ipadID := device("iPad")
	tablet, tabletID := device("Tablet")
	phone, phoneID := device("iPhone")
	id := f.createSessionKoeWire(t, ipad.KoeWire, koewireCreateProject(t, ipad.KoeWire, f.cwd))
	if got := agentOpenOn(f, id); got != "" {
		t.Fatalf("a new session is open on %q, want no device until one asks", got)
	}
	// Each answer says the view the device shows the session in now.
	show := func(c *termClient, own, want koewire.SessionView) {
		t.Helper()
		res, err := koewire.RPCSessionOpenView.ParseResult(c.mustDo(t, koewire.MethodSessionOpenView, &koewire.SessionOpenViewParams{SessionID: id, View: own}))
		if err != nil {
			t.Fatal(err)
		}
		if res.View == nil || *res.View != want {
			t.Fatalf("session.open_view answers the view %v, want %q", res.View, want)
		}
	}
	expect := func(what, want string) {
		t.Helper()
		eventually(t, what, func() bool { return agentOpenOn(f, id) == want })
	}

	show(phone, koewire.SessionViewChat, koewire.SessionViewChat)
	expect("the phone's chat to ask for nothing", "")
	show(ipad, koewire.SessionViewTerminal, koewire.SessionViewTerminal)
	expect("the iPad to get it", ipadID)
	show(tablet, koewire.SessionViewTerminal, koewire.SessionViewTerminal)
	expect("the tablet to take it from the iPad", tabletID)
	show(ipad, koewire.SessionViewTerminal, koewire.SessionViewTerminal)
	expect("the iPad to take it back", ipadID)

	// The iPad's Chat: it is nobody's, and the iPad showing the session
	// again asks for nothing.
	ipad.mustDo(t, koewire.MethodTerminalRelease, &koewire.TerminalReleaseParams{SessionID: id, Slot: "agent"})
	expect("the iPad's chat to release it", "")
	show(ipad, koewire.SessionViewTerminal, koewire.SessionViewChat)
	if got := agentOpenOn(f, id); got != "" {
		t.Fatalf("the iPad that chose the chat asked for it: open on %q", got)
	}

	// The phone's Terminal: from then on the phone showing the session asks
	// for it, though phones open sessions in chat.
	subscribeTerminal(t, phone, id, "agent", 50, 20, true)
	expect("the phone's Terminal to take it", phoneID)
	show(tablet, koewire.SessionViewTerminal, koewire.SessionViewTerminal)
	expect("the tablet to take it", tabletID)
	show(phone, koewire.SessionViewChat, koewire.SessionViewTerminal)
	expect("the phone that chose the terminal to take it back", phoneID)

	if res := ipad.Call(koewire.MethodSessionOpenView, &koewire.SessionOpenViewParams{SessionID: "00000000-0000-4000-8000-000000000000", View: koewire.SessionViewTerminal}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Fatalf("an unknown session: %+v, want not_found", res.Error)
	}
}

// Opening with a new device default can release the terminal without recording an explicit choice.
func TestSessionViewDeviceDefault(t *testing.T) {
	f := newTerminalFixture(t)
	cert, _ := pairedCert(t, f.fixture, "tablet")
	c := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))
	device := &termClient{KoeWire: c, id: c.Welcome.ClientID}
	check := func(view koewire.SessionView, wantTerminal bool) {
		t.Helper()
		device.mustDo(t, koewire.MethodSessionOpenView, &koewire.SessionOpenViewParams{SessionID: id, View: view})
		if got := agentOpenOn(f, id) != ""; got != wantTerminal {
			t.Fatalf("default %s: opened terminal %v, want %v", view, got, wantTerminal)
		}
	}
	check(koewire.SessionViewTerminal, true)
	check(koewire.SessionViewChat, false)
	check(koewire.SessionViewTerminal, true)
	device.mustDo(t, koewire.MethodTerminalRelease, &koewire.TerminalReleaseParams{SessionID: id, Slot: "agent"})
	check(koewire.SessionViewTerminal, false)
}
