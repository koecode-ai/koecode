// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Terminals over the protocol. A client subscribes to a session's terminal
// (agent or shell slot) and becomes one of its viewers (term.Viewer): the
// answer to terminal.subscribe carries the scrollback, and then the live
// terminal.out goes to it and the other subscribers only.
//
//   - Every client watches alongside the others, and the terminal is open
//     on one device at a time (protocol.md, «Terminals: open on one
//     device»): the one that took it last (drive, terminal.drive, typing),
//     which drives the size. A client that subscribes when nobody drives
//     drives without opening it. Every subscriber gets terminal.driver
//     after each change, with the device where the terminal is open. What
//     a client's terminal answers by itself (term.IsReport) is not typing:
//     it reaches the program and takes nothing.
//   - Where it is open changes only when a device takes it: a view that
//     closes (terminal.unsubscribe) or a connection that
//     goes leaves it open on its device, whose open view gets it back when
//     it subscribes again (resume), also while the device's older
//     connection has not gone yet. A client with no device that comes back
//     (a command-line client) leaves it open on no device.
//   - terminal.resize from a viewer that does not drive is only remembered.
//
// Terminal frames go to one connection, without seq (they are streams:
// terminal.out, terminal.driver, terminal.closed). Each subscription's
// viewer is its lane, the only place its output waits, is coalesced and is
// dropped: the pump sends the next frame once the last one is written, so a
// subscription has at most one frame in the connection's queue, which
// counts against none of its limits (transport.Conn.SendTerminal). A client
// that reads slower than the terminal prints leaves the output in its
// viewer; past the viewer's bound (term.DefaultViewerQueue) it is replaced
// by one repaint, a reset and the whole scrollback, and the output
// continues after it with nothing lost or repeated.

// koewireTerminalReset is written before the scrollback when a KoeWire viewer that
// lost output repaints: a full reset (RIS) of its terminal.
const koewireTerminalReset = "\x1bc"

// dumpOverhead is what a frame with a terminal dump takes besides it: the
// keys, the session id, the slot, the size and the driver.
const dumpOverhead = 512

// dumpLimit is the most bytes a viewer's dump may take so that the answer
// to terminal.subscribe, and every repaint after it (a terminal.out with
// the reset before the dump), fit in a
// frame of the connection: budget is the call's result budget, which is
// never larger than what one of those frames may take (rpc.Budgeter); the
// dump is estimated as base64, the costliest encoding. 0 is no limit.
func dumpLimit(budget int) int {
	if budget <= 0 {
		return 0
	}
	return max((budget-dumpOverhead)/4*3-len(koewireTerminalReset), 1)
}

// termKey names a terminal: a session and a slot.
type termKey struct {
	session string
	slot    term.Slot
}

// termSub is one connection's subscription to a terminal; its pump
// goroutine turns the viewer's events into frames.
type termSub struct {
	key    termKey
	v      *term.Viewer
	binary bool // the kind of the client's frames
	routed bool // a routed slot's terminal (RouteTerminals)
	// callID is the terminal.subscribe call that made it: only that
	// call's answer lets its output flow, or ends it when it failed.
	callID string
	cancel context.CancelFunc
	// ready is closed once the answer to terminal.subscribe is out: the
	// pump waits for it.
	ready     chan struct{}
	readyOnce sync.Once
	done      chan struct{}
	// replaced is set when a new subscription of the connection takes
	// this one's place: its viewer is not its pump's to close.
	replaced atomic.Bool
}

// connTerms is a connection's terminal state.
type connTerms struct {
	subs map[termKey]*termSub
}

func (d *Dispatcher) connTermsLocked(c *Conn) *connTerms {
	ct := d.terms[c]
	if ct == nil {
		ct = &connTerms{subs: map[termKey]*termSub{}}
		d.terms[c] = ct
	}
	return ct
}

func (d *Dispatcher) subscription(c *Conn, key termKey) *termSub {
	d.mu.Lock()
	defer d.mu.Unlock()
	if ct := d.terms[c]; ct != nil {
		return ct.subs[key]
	}
	return nil
}

// removeSub forgets s, and reports whether it was still c's subscription
// (one that was replaced or unsubscribed is gone already).
func (d *Dispatcher) removeSub(c *Conn, s *termSub) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	ct := d.terms[c]
	if ct == nil || ct.subs[s.key] != s {
		return false
	}
	delete(ct.subs, s.key)
	return true
}

// dropSub ends c's subscription to key, if any, and waits for its pump, so
// nothing of it reaches the client after what is sent next.
func (d *Dispatcher) dropSub(c *Conn, key termKey) {
	if s := d.takeSub(c, key); s != nil {
		s.end()
	}
}

// takeSub forgets c's subscription to key and returns it (nil when there is
// none); it goes on until end.
func (d *Dispatcher) takeSub(c *Conn, key termKey) *termSub {
	d.mu.Lock()
	defer d.mu.Unlock()
	var s *termSub
	if ct := d.terms[c]; ct != nil {
		s = ct.subs[key]
		delete(ct.subs, key)
	}
	return s
}

// end stops the subscription and waits for its pump.
func (s *termSub) end() {
	s.cancel()
	s.v.Close()
	<-s.done
}

// dropTerminals ends every subscription of a connection that closed.
func (d *Dispatcher) dropTerminals(c *Conn) {
	d.mu.Lock()
	ct := d.terms[c]
	delete(d.terms, c)
	delete(d.termClients, c.ID())
	d.mu.Unlock()
	if ct == nil {
		return
	}
	for _, s := range ct.subs {
		s.v.Close()
		s.cancel()
	}
}

// termCall is the connection terminal call call came on and the terminal
// it names (termKeyOf).
func (d *Dispatcher) termCall(call rpc.Call, sessionID, slot string) (*Conn, termKey, error) {
	c, err := callConn(call)
	if err != nil {
		return nil, termKey{}, err
	}
	key, err := d.termKeyOf(sessionID, slot)
	return c, key, err
}

// termKeyOf checks the slot of a terminal call: a session's (agent,
// shell) or a routed one (RouteTerminals).
func (d *Dispatcher) termKeyOf(sessionID, slot string) (termKey, error) {
	switch s := term.Slot(slot); s {
	case term.SlotAgent, term.SlotShell:
		return termKey{session: sessionID, slot: s}, nil
	default:
		if d.route(s) != nil {
			return termKey{session: sessionID, slot: s}, nil
		}
		return termKey{}, rpc.Fail(koewire.RPCErrorCodeNotFound, "no terminal slot "+slot, texts.TerminalUnknownSlot(slot))
	}
}

// terminal is the terminal of key. With start (a subscription) the shell
// slot and an on-demand agent terminal are started when they do not run;
// without it, only a terminal whose process runs now is found. A routed
// slot's comes from its route, and may have ended.
func (d *Dispatcher) terminal(key termKey, start bool, cols, rows uint16) (*term.Terminal, error) {
	if r := d.route(key.slot); r != nil {
		return r.find(key.session)
	}
	switch {
	case !start:
		// Input alone: an on-demand agent terminal nobody watches is not
		// started for it (it is not running, as an unopened shell).
		t, err := d.mgr.RunningTerminal(key.session, key.slot)
		d.followOpenOn(key, t)
		return t, err
	case key.slot == term.SlotShell:
		return d.mgr.Shell(key.session, cols, rows)
	}
	t, err := d.mgr.Terminal(key.session, key.slot)
	d.followOpenOn(key, t)
	return t, err
}

// followOpenOn makes the session keep where its agent terminal t is open
// (Session.agent_terminal_open_on): a terminal nobody opened yet opens on
// the device the one before it was open on, and each change is saved and
// published. Followed once per terminal; nil and other slots are left.
func (d *Dispatcher) followOpenOn(key termKey, t *term.Terminal) {
	if t == nil || key.slot != term.SlotAgent {
		return
	}
	id := key.session
	t.FollowOpenOn(d.mgr.AgentTerminalOpenOn(id), func(device string) { d.mgr.SetAgentTerminalOpenOn(id, device) })
}

// terminalRelease is the user choosing the chat on the caller's device: a
// terminal open on that device is open on no device now, and so is a
// session's agent terminal that is not running (Session.agent_terminal_open_on).
// One open on another device stays.
func (d *Dispatcher) terminalRelease(call rpc.Call, m *koewire.TerminalReleaseParams) (*koewire.TerminalReleaseResult, error) {
	c, key, err := d.termCall(call, m.SessionID, m.Slot)
	if err != nil {
		return nil, err
	}
	device := terminalIdentity(c)
	d.releaseTerminal(key, device)
	d.chooseView(c, key, koewire.SessionViewChat)
	return nil, nil
}

// Only the explicit Chat action records a choice. Applying a local
// default must let the next change of default take effect too.
func (d *Dispatcher) releaseTerminal(key termKey, device string) {
	if t, err := d.terminal(key, false, 0, 0); err == nil && t != nil {
		t.Release(device)
	}
	if key.slot == term.SlotAgent {
		d.mgr.ReleaseAgentTerminal(key.session, device)
	}
}

// sessionOpenView is a device showing the session to its user
// (session.open_view): when the view it shows it in is the terminal, it
// asks for the agent terminal and gets it. A client without a device
// identity changes nothing. It answers with the view the device shows the
// session in now.
func (d *Dispatcher) sessionOpenView(call rpc.Call, m *koewire.SessionOpenViewParams) (*koewire.SessionOpenViewResult, error) {
	c, err := callConn(call)
	if err != nil {
		return nil, err
	}
	if _, ok := d.mgr.Session(m.SessionID); !ok {
		return nil, session.ErrNotFound
	}
	d.mgr.Wake(m.SessionID)
	device, stable := clientIdentity(c.Principal())
	key := termKey{session: m.SessionID, slot: term.SlotAgent}
	if stable && d.mgr.OpensInTerminal(m.SessionID, device, m.View) {
		if t, err := d.terminal(key, false, 0, 0); err == nil && t != nil {
			t.Give(device)
		}
		d.mgr.GiveAgentTerminal(m.SessionID, device)
	} else if stable && d.mgr.AgentTerminalOpenOn(m.SessionID) == device {
		d.releaseTerminal(key, device)
	}
	view := koewire.SessionViewChat
	if stable && d.mgr.AgentTerminalOpenOn(m.SessionID) == device {
		view = koewire.SessionViewTerminal
	}
	return &koewire.SessionOpenViewResult{View: &view}, nil
}

// chooseView records the user's Chat or Terminal on c's device for a
// session's agent (session.Manager.ChooseView).
func (d *Dispatcher) chooseView(c *Conn, key termKey, view koewire.SessionView) {
	if key.slot != term.SlotAgent {
		return
	}
	if device, stable := clientIdentity(c.Principal()); stable {
		d.mgr.ChooseView(key.session, device, view)
	}
}

// termErr is a failed terminal call's error: a terminal that ended counts as
// a session that is not running.
func termErr(err error) error {
	if errors.Is(err, term.ErrClosed) {
		return session.ErrNotRunning
	}
	if co, ok := errors.AsType[*session.ChatOnlyError](err); ok {
		return rpc.Fail(koewire.RPCErrorCodeUnavailable, err.Error(), co.Detail)
	}
	return err
}

// terminalRoute is a slot whose terminals a domain serves (RouteTerminals).
type terminalRoute struct {
	find func(id string) (*term.Terminal, error)
}

// RouteTerminals makes the terminal.* calls and frames with slot reach the
// terminals find returns: session_id is the id find looks up, and its error
// is the call's (not_found for an id it does not know). The terminal may have ended: a subscriber then gets its last screen
// and the end (terminal.closed), what it types is dropped, and closing it
// only ends the subscription. A routed slot is not a session's: the
// session layer does not hear of its input. Call it before serving; the
// session slots (agent, shell) cannot be routed.
func (d *Dispatcher) RouteTerminals(slot string, find func(id string) (*term.Terminal, error)) {
	s := term.Slot(slot)
	if s == term.SlotAgent || s == term.SlotShell || s == "" || find == nil {
		panic("server: cannot route terminal slot " + strconv.Quote(slot))
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.routes == nil {
		d.routes = map[term.Slot]*terminalRoute{}
	}
	d.routes[s] = &terminalRoute{find: find}
}

// route is slot's route, nil for a session slot or one nobody routed.
func (d *Dispatcher) route(slot term.Slot) *terminalRoute {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.routes[slot]
}

// termSize converts a client size: a size that is not positive is
// "unknown" (0), and one larger than a terminal may be is cut to
// term.MaxCols×term.MaxRows (term clamps every size again; this is so the
// answer says the size the terminal takes).
func termSize(cols, rows int64) (uint16, uint16) {
	if cols <= 0 || rows <= 0 {
		return 0, 0
	}
	return term.ClampSize(uint16(min(cols, math.MaxUint16)), uint16(min(rows, math.MaxUint16)))
}

// terminalSubscribe makes the caller a viewer of the terminal. Its output
// starts once the answer is out (terminalAnswered), so nothing of it
// reaches the client before the scrollback.
func (d *Dispatcher) terminalSubscribe(call rpc.Call, m *koewire.TerminalSubscribeParams) (*koewire.TerminalSubscribeResult, error) {
	c, key, err := d.termCall(call, m.SessionID, m.Slot)
	if err != nil {
		return nil, err
	}
	routed := d.route(key.slot) != nil
	var cols, rows uint16
	if m.Cols != nil && m.Rows != nil {
		cols, rows = termSize(*m.Cols, *m.Rows)
	}
	t, err := d.terminal(key, true, cols, rows)
	if err != nil {
		return nil, termErr(err)
	}
	d.forgetRevoked(t)
	// Subscribing again is not idempotent: the old subscription ends
	// quietly, in the same step as the new one starts (term's Replace),
	// and when it drove the new one drives, so the other subscribers never
	// hear that nobody drives.
	old := d.takeSub(c, key)
	if old != nil {
		// Its pump sends nothing more and leaves its viewer: the new
		// subscription replaces it or, when none is made, it is closed
		// here.
		old.replaced.Store(true)
		old.cancel()
		defer func() {
			old.v.Close()
			<-old.done
		}()
	}

	// A client always watches alongside the others.
	side := c.koewire()
	if side == nil {
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the connection is closed")
	}
	drive := m.Drive != nil && *m.Drive
	resume := m.Resume != nil && *m.Resume
	// The dump fits in the answer, and so does every repaint's.
	maxDump := dumpLimit(call.ResultBudget)
	if d.noDumpLimit {
		maxDump = 0
	}
	opts := term.SubscribeOptions{ID: c.ID(), Device: d.terminalDevice(c), Cols: cols, Rows: rows, Drive: drive, Resume: resume, AllowEnded: routed, MaxDump: maxDump}
	if old != nil {
		opts.Replace = old.v
	}
	v, buffer, err := t.Subscribe(opts)
	if errors.Is(err, term.ErrClosed) && key.slot == term.SlotAgent && !routed {
		// An on-demand agent terminal nobody watched may have stopped
		// between finding it and subscribing: the session starts another.
		if t, err = d.terminal(key, true, cols, rows); err == nil {
			v, buffer, err = t.Subscribe(opts)
		}
	}
	if err != nil {
		return nil, termErr(err)
	}
	if drive {
		d.chooseView(c, key, koewire.SessionViewTerminal)
	}
	ctx, cancel := context.WithCancel(c.Context())
	s := &termSub{key: key, v: v, binary: side.binary, routed: routed, callID: call.ID, cancel: cancel,
		ready: make(chan struct{}), done: make(chan struct{})}

	d.mu.Lock()
	if d.closed || c.Closing() {
		// What terminalDevice recorded of a connection that is gone goes
		// with it: dropTerminals may have run already.
		delete(d.termClients, c.ID())
		d.mu.Unlock()
		cancel()
		v.Close()
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the connection is closed")
	}
	d.connTermsLocked(c).subs[key] = s
	d.wg.Add(1)
	d.mu.Unlock()
	// The output flows once the answer (with the scrollback) is written.
	call.AfterAnswer(func(res *koewire.RPCResult, _ bool) {
		if res.Error == nil {
			d.terminalAnswered(c, key, call.ID)
		} else {
			d.terminalFailed(c, key, call.ID)
		}
	})

	d.log.Debug("terminal subscribed", "client", c.ID(), "session", key.session, "slot", key.slot,
		"drive", drive, "resume", resume, "cols", cols, "rows", rows)
	go d.pumpTerminal(ctx, c, s)
	joined := v.Joined()
	res := &koewire.TerminalSubscribeResult{Buffer: buffer, Cols: int64(joined.Cols), Rows: int64(joined.Rows)}
	res.DriverClientID, res.OpenOn, res.OpenOnClientID, res.OpenOnDevice = d.driverFields(joined)
	return res, nil
}

// terminalIdentity is c's device as where a terminal is open names it
// (welcome.terminal_device, open_on_device, Session.agent_terminal_open_on):
// its device, the same on each of its connections, or its connection for a
// client with no device that comes back, which term names by its id.
func terminalIdentity(c *Conn) string {
	if device, stable := clientIdentity(c.Principal()); stable {
		return device
	}
	return c.ID()
}

// terminalDevice names c's device for where a terminal is open, the same on
// each of its connections (clientIdentity); "" for a client with no device
// that comes back (term then takes its connection). It records what the
// client is, for driverFields.
func (d *Dispatcher) terminalDevice(c *Conn) string {
	device, stable := clientIdentity(c.Principal())
	if !stable {
		device = ""
	}
	info := koewire.ClientInfo{Kind: koewire.ClientKindCLI}
	if ci := c.Client().ClientInfo(); ci != nil {
		info = *ci
	}
	if info.DeviceName == "" {
		if dev, ok := c.Device(); ok {
			info.DeviceName = dev.Name
		}
	}
	d.mu.Lock()
	if d.termDevices == nil {
		d.termDevices, d.termClients = map[string]koewire.ClientInfo{}, map[string]koewire.ClientInfo{}
	}
	if device != "" {
		d.termDevices[device] = info
	}
	d.termClients[c.ID()] = info
	d.mu.Unlock()
	return device
}

// forgetRevoked forgets the device t is open on, away, when it is a paired
// device no longer in the store: it was revoked while nobody watched t
// (DeviceRevoked).
func (d *Dispatcher) forgetRevoked(t *term.Terminal) {
	device, id := t.OpenOn()
	srv := d.server()
	if device == "" || id != "" || srv == nil || srv.cfg.Devices == nil || strings.HasPrefix(device, "app:") {
		return
	}
	if _, paired := srv.cfg.Devices.Get(device); !paired {
		t.Forget(device)
	}
}

// driverFields are the fields of terminal.driver (and of the answer to
// terminal.subscribe) that say who drives and where the terminal is open.
func (d *Dispatcher) driverFields(ev term.Event) (driver *string, openOn *koewire.ClientInfo, openID, openDevice *string) {
	if ev.DriverID != "" {
		driver = &ev.DriverID
	}
	if ev.OpenOn != "" {
		openDevice = &ev.OpenOn
		d.mu.Lock()
		info, ok := d.termClients[ev.OpenID]
		if !ok {
			info, ok = d.termDevices[ev.OpenOn]
		}
		d.mu.Unlock()
		if ok {
			openOn = &info
		}
	}
	if ev.OpenID != "" {
		openID = &ev.OpenID
	}
	return driver, openOn, openID, openDevice
}

// terminalAnswered lets the output of c's subscription to the terminal
// flow, once the answer to its terminal.subscribe (call id) was sent.
func (d *Dispatcher) terminalAnswered(c *Conn, key termKey, id string) {
	if s := d.subscription(c, key); s != nil && s.callID == id {
		s.readyOnce.Do(func() { close(s.ready) })
	}
}

// terminalFailed ends the subscription terminal.subscribe (call id) made
// when the client was told the call failed (the answer did not fit in a
// frame): it never shows the terminal, so
// it must not stay a viewer that drives the size or gets the output.
func (d *Dispatcher) terminalFailed(c *Conn, key termKey, id string) {
	if s := d.subscription(c, key); s != nil && s.callID == id && d.removeSub(c, s) {
		d.log.Debug("terminal subscription dropped: its answer failed", "client", c.ID(), "session", key.session, "slot", key.slot)
		s.cancel()
		s.v.Close()
		<-s.done
	}
}

// pumpTerminal sends a viewer's events to its connection until the
// subscription ends.
func (d *Dispatcher) pumpTerminal(ctx context.Context, c *Conn, s *termSub) {
	defer d.wg.Done()
	defer close(s.done)
	defer func() {
		if !s.replaced.Load() {
			s.v.Close()
		}
	}()
	stop := context.AfterFunc(d.ctx, s.cancel)
	defer stop()

	select {
	case <-s.ready:
	case <-ctx.Done():
		d.removeSub(c, s)
		return
	}
	sid, slot := s.key.session, string(s.key.slot)
	for {
		ev, err := s.v.Next(ctx)
		if err != nil {
			// Closed by the dispatcher (unsubscribe, a new subscription,
			// the connection or the engine going away).
			d.removeSub(c, s)
			return
		}
		switch ev.Kind {
		case term.EventOutput:
			if !s.send(ctx, c, &koewire.TerminalOut{SessionID: sid, Slot: slot, Data: ev.Data}) {
				return
			}
		case term.EventResync:
			// The client read slower than the terminal printed, and its
			// viewer dropped what it could not hold: it repaints from the
			// whole scrollback. KoeWire has no repaint frame: the terminal is
			// reset and the scrollback written again.
			msg := &koewire.TerminalOut{SessionID: sid, Slot: slot, Data: append([]byte(koewireTerminalReset), ev.Data...)}
			if !s.send(ctx, c, msg) {
				return
			}
			d.log.Debug("terminal repainted", "client", c.ID(), "session", sid, "slot", slot, "dropped", s.v.Dropped())
		case term.EventDriver:
			msg := &koewire.TerminalDriver{SessionID: sid, Slot: slot, Cols: int64(ev.Cols), Rows: int64(ev.Rows)}
			msg.DriverClientID, msg.OpenOn, msg.OpenOnClientID, msg.OpenOnDevice = d.driverFields(ev)
			if !s.send(ctx, c, msg) {
				return
			}
		case term.EventExit:
			// The terminal's process ended: the client leaves the terminal
			// view. The last output was written before it.
			if !d.removeSub(c, s) {
				return
			}
			if err := c.sendKoeWire(ctx, &koewire.TerminalClosed{SessionID: sid, Slot: slot, Reason: koewire.TerminalClosedReasonExited}); err != nil {
				d.log.Debug("terminal.closed not sent", "client", c.ID(), "err", err)
			}
			return
		case term.EventDropped:
			// An EventResync follows once the queued output is read.
		}
	}
}

// send writes one frame of the subscription to its connection and waits
// for its written report, so that the subscription has at most one frame
// in the connection's queue: meanwhile the viewer holds what comes next. It
// returns false when the frame was not written (the connection ended) or
// the subscription ended first.
func (s *termSub) send(ctx context.Context, c *Conn, msg koewire.Message) bool {
	data, err := koewireEncode(koewire.NewFrame(msg), s.binary)
	if err != nil {
		return false
	}
	written := make(chan bool, 1)
	if c.tc.SendTerminal(data, s.binary, func(ok bool) { written <- ok }) != nil {
		return false
	}
	select {
	case ok := <-written:
		return ok
	case <-ctx.Done():
		return false
	}
}

func (d *Dispatcher) terminalUnsubscribe(call rpc.Call, m *koewire.TerminalUnsubscribeParams) (*koewire.TerminalUnsubscribeResult, error) {
	c, key, err := d.termCall(call, m.SessionID, m.Slot)
	if err != nil {
		return nil, err
	}
	d.dropSub(c, key)
	return nil, nil
}

// typeInto writes what a client typed in a terminal (terminal.in). A
// subscriber that types takes the driver role (its terminal's reports do
// not, and the session layer does not hear of them); a client that is not
// subscribed still reaches the PTY, as with the Mac app, when its process
// runs: a terminal that is not running (a shell not opened, or an
// on-demand agent terminal nobody watches, which is not started for input
// alone) refuses it as not_running, and the agent slot of a session
// without an agent terminal (Codex, provider.TerminalNever) as
// unavailable. The session layer takes note of it first (TerminalInput):
// what it submits in the agent terminal is then known to come from its
// device.
func (d *Dispatcher) typeInto(c *Conn, sessionID, slot string, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	key, err := d.termKeyOf(sessionID, slot)
	if err != nil {
		return err
	}
	routed := d.route(key.slot) != nil
	if !routed && !term.IsReport(data) {
		d.mgr.TerminalInput(key.session, key.slot, d.origin(c), data)
	}
	if s := d.subscription(c, key); s != nil {
		err = s.v.Input(data)
	} else {
		var t *term.Terminal
		if t, err = d.terminal(key, false, 0, 0); err == nil {
			err = t.Write(data)
		}
	}
	if routed && errors.Is(err, term.ErrClosed) {
		// What is typed into a process that ended goes nowhere, as in
		// the app.
		return nil
	}
	if errors.Is(err, term.ErrInputFull) {
		// What is typed into a process that does not read its input is
		// dropped whole, and the typist is told; term logs it.
		return errInputFull
	}
	return termErr(err)
}

// terminalPasteImages saves the images a client pastes in a session's
// terminal and types their paths there as a paste (term.PastedFiles), on the
// same way as its keys (typeInto). Whatever the terminal runs decides what a
// pasted path is: an agent attaches the image, a shell gets a word.
func (d *Dispatcher) terminalPasteImages(call rpc.Call, m *koewire.TerminalPasteImagesParams) (*koewire.TerminalPasteImagesResult, error) {
	c, key, err := d.termCall(call, m.SessionID, m.Slot)
	if err != nil {
		return nil, err
	}
	if d.route(key.slot) != nil {
		// Its id is not a session's, whose folder the images go to.
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no session terminal "+m.Slot, texts.TerminalUnknownSlot(m.Slot))
	}
	t, err := d.terminal(key, false, 0, 0)
	if err != nil {
		return nil, termErr(err)
	}
	paths, discard, err := d.mgr.SavePastedImages(key.session, m.Images)
	switch {
	case errors.Is(err, session.ErrBadImage):
		return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, err.Error(), texts.TerminalImageRefused())
	case errors.Is(err, session.ErrSaveImage):
		return nil, rpc.Fail(koewire.RPCErrorCodeInternal, err.Error(), texts.TerminalImageNotSaved())
	case err != nil:
		return nil, err
	}
	data, err := t.PastedFiles(paths)
	if err != nil {
		err = rpc.Fail(koewire.RPCErrorCodeInternal, err.Error(), texts.TerminalImageNotSaved())
	} else {
		err = d.typeInto(c, m.SessionID, m.Slot, data)
	}
	if err != nil {
		discard()
		return nil, err
	}
	return &koewire.TerminalPasteImagesResult{}, nil
}

// errInputFull answers a write to a terminal whose process has left its
// input queue full (term.ErrInputFull): the client, whose terminal.in has
// no answer, gets an engine.notice to it alone (Dispatcher.Message).
var errInputFull = rpc.Fail(koewire.RPCErrorCodeUnavailable, "input queue full", texts.TerminalInputFull())

// terminalResize applies a subscriber's new size when it drives; a viewer's
// is only remembered (for when it drives) and a client that is not
// subscribed is ignored.
func (d *Dispatcher) terminalResize(call rpc.Call, m *koewire.TerminalResizeParams) (*koewire.TerminalResizeResult, error) {
	c, key, err := d.termCall(call, m.SessionID, m.Slot)
	if err != nil {
		return nil, err
	}
	cols, rows := termSize(m.Cols, m.Rows)
	s := d.subscription(c, key)
	if s == nil || cols == 0 {
		return nil, nil
	}
	if _, err := s.v.Resize(cols, rows); err != nil && !errors.Is(err, term.ErrClosed) {
		d.log.Debug("terminal resize failed", "client", c.ID(), "session", key.session, "slot", key.slot, "err", err)
	}
	return nil, nil
}

// terminalDrive makes a subscriber the driver at its size.
func (d *Dispatcher) terminalDrive(call rpc.Call, m *koewire.TerminalDriveParams) (*koewire.TerminalDriveResult, error) {
	c, key, err := d.termCall(call, m.SessionID, m.Slot)
	if err != nil {
		return nil, err
	}
	s := d.subscription(c, key)
	if s == nil {
		return nil, rpc.Fail(koewire.RPCErrorCodeConflict, "not subscribed to terminal "+m.Slot, texts.TerminalNotSubscribed(m.Slot))
	}
	cols, rows := termSize(m.Cols, m.Rows)
	if err := s.v.Drive(cols, rows); err != nil {
		return nil, termErr(err)
	}
	d.chooseView(c, key, koewire.SessionViewTerminal)
	return nil, nil
}

// terminalClose ends the shell slot (its other viewers get
// terminal_force_unsubscribe). The agent's terminal is not closed this way,
// only with its session; the answer is the same. The
// method runs inline, on the connection's reader, so that the calls after it
// find the slot free; the shell's process group ends in the background
// (SIGTERM, then SIGKILL after the grace period), without holding up the
// reader.
func (d *Dispatcher) terminalClose(call rpc.Call, m *koewire.TerminalCloseParams) (*koewire.TerminalCloseResult, error) {
	c, key, err := d.termCall(call, m.SessionID, m.Slot)
	if err != nil {
		return nil, err
	}
	d.dropSub(c, key)
	if key.slot != term.SlotShell {
		d.log.Debug("terminal not closed by terminal.close", "client", c.ID(), "session", key.session, "slot", key.slot)
		return nil, nil
	}
	if err := d.mgr.CloseTerminal(key.session, term.SlotShell); err != nil && !errors.Is(err, session.ErrNotRunning) && !errors.Is(err, session.ErrNotFound) {
		d.log.Debug("shell close", "session", key.session, "err", err)
	}
	return nil, nil
}
