// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// Two clients paired over TCP+mTLS (by link and by PIN) that see the same
// events and each follow their own session; the agent's terminal with
// several viewers and a change of driver (a client cut in the middle of a
// turn is in clients_unix_test.go).

import (
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/wire/koewire"
)

// seqKey is a sequenced frame as two clients should both see it.
func seqKey(ev event) string {
	return fmt.Sprintf("%d %s %s", *ev.Seq, ev.Type, ev.session())
}

// sequenced are the frames with a seq above after, of the sessions given.
func sequenced(evs []event, after uint64, sessions ...string) []event {
	var out []event
	for _, ev := range evs {
		if ev.Seq != nil && *ev.Seq > after && contains(sessions, ev.session()) {
			out = append(out, ev)
		}
	}
	return out
}

func maxSeq(evs []event) uint64 {
	var m uint64
	for _, ev := range evs {
		if ev.Seq != nil && *ev.Seq > m {
			m = *ev.Seq
		}
	}
	return m
}

// has says whether one of evs is about session and match accepts it.
func has(evs []event, session string, match func(event, string) bool) bool {
	for _, ev := range evs {
		if match(ev, session) {
			return true
		}
	}
	return false
}

// loopbackLink checks the advertised fixture address and directs the test
// client to the loopback-only listener.
func loopbackLink(t *testing.T, e *engine, s string) string {
	t.Helper()
	l, err := pairlink.ParseLink(s)
	if err != nil {
		t.Fatalf("link %q: %v", s, err)
	}
	if _, port, _ := net.SplitHostPort(e.tcpAddr); port != strconv.Itoa(l.Port) {
		t.Fatalf("link %q: port is not the engine's (%s)", s, e.tcpAddr)
	}
	if l.Name != e.name || l.Token == "" || len(l.FP) != 64 {
		t.Fatalf("link %+v", l)
	}
	if len(l.Hosts) != 1 || l.Hosts[0] != "192.0.2.1" {
		t.Fatalf("link hosts %q, want 192.0.2.1 alone", l.Hosts)
	}
	l.Hosts[0] = "127.0.0.1"
	return l.String()
}

// TestE2EPairedClients: two clients paired over TCP+mTLS, by link and by
// PIN, see the same events and each follow their own session.
func TestE2EPairedClients(t *testing.T) {
	e := startEngineTCP(t, script.Script{Turns: [][]script.Step{script.DefaultTurn(), script.DefaultTurn()}})
	s1 := e.newSession(t, "s1")
	s2 := e.newSession(t, "s2")
	cfgA, cfgB := t.TempDir(), t.TempDir()

	// A pairs by link: the engine's fp is pinned from the link.
	link, _, pairing := e.openPairing(t)
	code, out, errOut := e.client(t, "pair", loopbackLink(t, e, link), "--config-dir", cfgA, "--device-name", "cliente A")
	if code != 0 || !strings.Contains(out, "Paired with «"+e.name+"»") {
		t.Fatalf("pair by link: %d\n%s%s", code, out, errOut)
	}
	if code := pairing.Wait(t); code != 0 {
		t.Fatalf("koecode pair ended with %d\n%s", code, pairing.Err.String())
	}
	private.Check(t, filepath.Join(cfgA, "client.key"), filepath.Join(cfgA, "client.crt"), filepath.Join(cfgA, "engines.json"))

	// B pairs by PIN, as the iPhone does: the certificate trusted on first
	// use, then pinned.
	_, pin, pairing := e.openPairing(t)
	engB := clientJSON[client.Engine](t, e, "pair", "--host", e.tcpAddr, "--pin", pin, "--config-dir", cfgB, "--device-name", "cliente B")
	if code := pairing.Wait(t); code != 0 {
		t.Fatalf("koecode pair ended with %d\n%s", code, pairing.Err.String())
	}
	info := clientJSON[koewire.EngineInfoResult](t, e, "info")
	if engB.EngineID != info.Engine.EngineID || engB.FP == "" || engB.DeviceID == "" {
		t.Fatalf("engine B %+v, info %+v", engB, info.Engine)
	}

	// A by the engine's name, B by host:port: both over TCP+mTLS.
	remoteA := []string{"--engine", e.name, "--config-dir", cfgA}
	remoteB := []string{"--engine", e.tcpAddr, "--config-dir", cfgB}
	code, out, errOut = e.client(t, append([]string{"info"}, remoteA...)...)
	if code != 0 || !strings.Contains(out, "Connected over TCP+mTLS to") {
		t.Fatalf("info A: %d\n%s%s", code, out, errOut)
	}
	// A paired device may not list the devices (the method's x-auth:
	// ../protocol/schema/koewire/README.md, «Who may call a method»); the engine's machine
	// may.
	if code, _, errOut := e.client(t, append([]string{"devices"}, remoteB...)...); code != 1 || !strings.Contains(errOut, "unauthorized") {
		t.Fatalf("devices from a device: %d %s", code, errOut)
	}
	devices := clientJSON[[]koewire.PairedDevice](t, e, "devices")
	if len(devices) != 2 {
		t.Fatalf("devices %+v", devices)
	}

	// Each follows the whole engine, and each attaches to its own session.
	watchA := e.attach(t, append([]string{"--watch", "--json"}, remoteA...)...)
	watchB := e.attach(t, append([]string{"--watch", "--json"}, remoteB...)...)
	watchA.WaitErr(t, "watching the whole engine")
	watchB.WaitErr(t, "watching the whole engine")
	attA := e.attach(t, append([]string{"s1", "--json"}, remoteA...)...)
	attB := e.attach(t, append([]string{"s2", "--json"}, remoteB...)...)
	attA.WaitErr(t, "attached to «s1» ("+s1.ID+")")
	attB.WaitErr(t, "attached to «s2» ("+s2.ID+")")
	before := max(maxSeq(watchA.events(t)), maxSeq(watchB.events(t)))

	// A turn in each session, each sent by a different client.
	turnA := clientAsync[client.Turn](t, e, append([]string{"send", "s1", "desde A", "--wait"}, remoteA...)...)
	turnB := clientAsync[client.Turn](t, e, append([]string{"send", "s2", "desde B", "--wait"}, remoteB...)...)
	if turn := await(t, turnA, "A's turn"); turn.Outcome != client.OutcomeFinished || !strings.Contains(turn.Response, "desde A") {
		t.Fatalf("A's turn %+v", turn)
	}
	if turn := await(t, turnB, "B's turn"); turn.Outcome != client.OutcomeFinished || !strings.Contains(turn.Response, "desde B") {
		t.Fatalf("B's turn %+v", turn)
	}

	// Both watchers see the same sequenced events of both sessions.
	for _, w := range []*proc{watchA, watchB} {
		w.waitEvent(t, "s1 finished", func(ev event) bool { return turnFinished(ev, s1.ID) })
		w.waitEvent(t, "s2 finished", func(ev event) bool { return turnFinished(ev, s2.ID) })
	}
	time.Sleep(300 * time.Millisecond) // the last frames of the turns
	evA := sequenced(watchA.events(t), before, s1.ID, s2.ID)
	evB := sequenced(watchB.events(t), before, s1.ID, s2.ID)
	keysA, keysB := make([]string, len(evA)), make([]string, len(evB))
	for i, ev := range evA {
		keysA[i] = seqKey(ev)
	}
	for i, ev := range evB {
		keysB[i] = seqKey(ev)
	}
	if strings.Join(keysA, "\n") != strings.Join(keysB, "\n") {
		t.Fatalf("the watchers saw different events:\nA:\n%s\nB:\n%s", strings.Join(keysA, "\n"), strings.Join(keysB, "\n"))
	}
	for what, match := range map[string]func(event, string) bool{"the start": turnStarted, "the end": turnFinished} {
		if !has(evA, s1.ID, match) || !has(evA, s2.ID, match) {
			t.Fatalf("the watchers lack %s of the turn of both sessions:\n%s", what, strings.Join(keysA, "\n"))
		}
	}

	// Each attached client followed its own session only, its chat items
	// among them.
	attA.waitEvent(t, "s1 finished", func(ev event) bool { return turnFinished(ev, s1.ID) })
	attB.waitEvent(t, "s2 finished", func(ev event) bool { return turnFinished(ev, s2.ID) })
	for _, c := range []struct {
		p           *proc
		own, others string
	}{{attA, s1.ID, s2.ID}, {attB, s2.ID, s1.ID}} {
		items := 0
		for _, ev := range c.p.events(t) {
			if ev.session() == c.others {
				t.Fatalf("%s showed a frame of the other session: %+v", c.p.Name, ev)
			}
			if ev.Type == string(koewire.TypeChatUpsert) && ev.session() == c.own {
				items++
			}
		}
		if items == 0 {
			t.Fatalf("%s got no chat item of its session:\n%s", c.p.Name, c.p.Out.String())
		}
	}

	for _, p := range []*proc{attA, attB, watchA, watchB} {
		p.leave(t, "\x04")
	}
}

// TestE2ETerminalViewers: the agent's terminal with several viewers and a
// change of driver.
func TestE2ETerminalViewers(t *testing.T) {
	e := startEngine(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}})
	s := e.newSession(t, "t1")

	// A watches the agent's terminal and drives it; B and C join as
	// viewers that ask to drive (--json, to see the driver changes).
	a := e.attach(t, s.ID, "--terminal")
	a.WaitOut(t, "✻ fakeclaude")
	b := e.attach(t, s.ID, "--terminal", "--json")
	c := e.attach(t, "t1", "--terminal", "--json")
	for _, p := range []*proc{b, c} {
		p.WaitOut(t, `"type":"terminal.subscribed"`)
		p.WaitOut(t, `"type":"terminal.driver"`)
	}
	drivers := func(p *proc) []string {
		var ids []string
		for _, ev := range p.events(t, string(koewire.TypeTerminalDriver)) {
			if id, _ := ev.Message["driver_client_id"].(string); id != "" && (len(ids) == 0 || ids[len(ids)-1] != id) {
				ids = append(ids, id)
			}
		}
		return ids
	}
	// The last to subscribe drives; then A types a prompt and drives
	// again. Every viewer is told, sees the turn's output and keeps
	// watching.
	last := func(p *proc) string {
		if d := drivers(p); len(d) > 0 {
			return d[len(d)-1]
		}
		return ""
	}
	agreed := func() bool { return last(b) != "" && last(b) == last(c) }
	testutil.Eventually(t, "the viewers to agree on the driver", waitTimeout, agreed)
	time.Sleep(300 * time.Millisecond)
	if !agreed() {
		t.Fatalf("the driver keeps changing: %v, %v", drivers(b), drivers(c))
	}
	prev := last(b)
	a.Keys(t, "hola\r")
	testutil.Eventually(t, "the viewers to agree on a new driver", waitTimeout, func() bool { return agreed() && last(b) != prev })
	for _, p := range []*proc{b, c} {
		p.WaitOut(t, `"type":"terminal.out"`) // the turn A typed
	}
	if strings.Contains(a.Out.String(), "[the agent's terminal") ||
		len(b.events(t, string(koewire.TypeTerminalClosed))) > 0 ||
		len(c.events(t, string(koewire.TypeTerminalClosed))) > 0 {
		t.Fatal("a multi-viewer subscriber lost the terminal")
	}

	for _, p := range []*proc{a, b, c} {
		p.leave(t, "\x1d\x04")
	}
}
