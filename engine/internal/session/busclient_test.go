// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

// The in-process client of the session tests: the manager's event bus read
// as a KoeWire client sees it (the bus events are KoeWire frames, sent with a seq),
// and the client's calls sent as KoeWire rpc frames that become calls of the
// session API, as the engine's KoeWire methods make them. No transport is
// involved: the frames go through an in-memory pipe, encoded with the real
// KoeWire codec.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// errPipeClosed is returned once either end closed the pipe.
var errPipeClosed = errors.New("bus client: closed")

// pipeConn is one end of a pipe.
type pipeConn struct {
	out  chan<- []byte
	in   <-chan []byte
	done chan struct{}
	once *sync.Once
}

// pipe returns two connected ends; buffer frames may wait in each
// direction before Send blocks.
func pipe(buffer int) (a, b *pipeConn) {
	if buffer <= 0 {
		buffer = 1024
	}
	ab := make(chan []byte, buffer)
	ba := make(chan []byte, buffer)
	done := make(chan struct{})
	once := &sync.Once{}
	return &pipeConn{out: ab, in: ba, done: done, once: once}, &pipeConn{out: ba, in: ab, done: done, once: once}
}

// Send encodes and sends a frame.
func (c *pipeConn) Send(ctx context.Context, f koewire.Frame) error {
	b, err := koewire.Encode(f)
	if err != nil {
		return err
	}
	select {
	case c.out <- b:
		return nil
	case <-c.done:
		return errPipeClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Recv receives and decodes the next frame.
func (c *pipeConn) Recv(ctx context.Context) (koewire.Frame, error) {
	select {
	case b := <-c.in:
		return koewire.Decode(b)
	case <-c.done:
		// Frames sent before the close are still delivered.
		select {
		case b := <-c.in:
			return koewire.Decode(b)
		default:
		}
		return koewire.Frame{}, errPipeClosed
	case <-ctx.Done():
		return koewire.Frame{}, ctx.Err()
	}
}

// Close closes both ends.
func (c *pipeConn) Close() { c.once.Do(func() { close(c.done) }) }

// serveBus plays the engine side of conn over m until ctx ends, the pipe is
// closed or sub is cut off (too slow, ErrSlowSubscriber, even while a send
// is blocked): every event of sub is sent with an increasing seq, and the
// client's rpc frames are answered by the engine's session methods
// (server.RegisterSessionCalls) on a registry of their own. It closes sub when it
// returns.
func serveBus(ctx context.Context, m *session.Manager, sub *session.Subscription, conn *pipeConn) error {
	ctx, cancel := context.WithCancel(ctx)
	reg := rpc.NewRegistry(nil)
	server.RegisterSessionCalls(reg, m, server.SessionCallHooks{Ctx: ctx})
	// The calls still running end once ctx does.
	defer reg.Wait()
	defer cancel()
	defer sub.Close()

	errc := make(chan error, 3)
	go func() {
		// The sender may be stuck writing to a client that stopped reading:
		// the cut-off still ends the connection.
		select {
		case <-sub.Done():
			errc <- sub.Err()
		case <-ctx.Done():
		}
	}()
	var (
		sendMu sync.Mutex
		seq    uint64
	)
	rc := &busRPCConn{ctx: ctx, cancel: cancel, send: func(msg koewire.Message) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		return conn.Send(ctx, koewire.NewFrame(msg))
	}}
	go func() {
		for {
			ev, err := sub.Next(ctx)
			if err != nil {
				errc <- err
				return
			}
			sendMu.Lock()
			seq++
			err = conn.Send(ctx, koewire.NewFrame(ev.Frame).WithSeq(seq))
			sendMu.Unlock()
			if err != nil {
				errc <- err
				return
			}
		}
	}()
	go func() {
		for {
			f, err := conn.Recv(ctx)
			if err != nil {
				errc <- err
				return
			}
			call, ok := f.Msg.(*koewire.RPC)
			if !ok {
				continue
			}
			// The registry runs the calls as the engine does (x-concurrency):
			// one that blocks (typing a prompt) leaves the connection reading
			// (a cancel during a prompt).
			reg.Dispatch(rc, busPrincipal, call)
		}
	}()
	return <-errc
}

// busPrincipal is the bus client as the registry sees it: a local client.
var busPrincipal = &rpc.Principal{Role: rpc.RoleCLI, ClientID: "bus"}

// busRPCConn is the engine's end of the pipe as the registry needs it
// (rpc.Conn): its answers go out through send.
type busRPCConn struct {
	ctx    context.Context
	cancel context.CancelFunc
	send   func(koewire.Message) error
}

func (c *busRPCConn) Send(_ context.Context, msg koewire.Message) error { return c.send(msg) }
func (c *busRPCConn) Close()                                            { c.cancel() }
func (c *busRPCConn) Context() context.Context                          { return c.ctx }

// event is one frame the client read, with what it changed in the client's
// copy of the engine's state: the session before and after a
// session.upsert or session.patch, and the chat item before a chat.upsert
// (nil when it is new).
type event struct {
	msg      koewire.Message
	prev, s  *koewire.Session
	prevItem *koewire.ChatItem
}

// item is the chat item of a chat.upsert, nil for any other frame.
func (e event) item() *koewire.ChatItem {
	if u, ok := e.msg.(*koewire.ChatUpsert); ok {
		return &u.Item
	}
	return nil
}

// tracker keeps a client's copy of the sessions and chat items from the
// events it reads, as a KoeWire client does.
type tracker struct {
	sessions map[string]*koewire.Session
	items    map[string]koewire.ChatItem // session id + "/" + item id
}

func newTracker(m *session.Manager) *tracker {
	t := &tracker{sessions: map[string]*koewire.Session{}, items: map[string]koewire.ChatItem{}}
	for _, s := range m.Sessions() {
		c := s
		t.sessions[s.ID] = &c
	}
	return t
}

// apply records msg and returns it as an event.
func (t *tracker) apply(msg koewire.Message) event {
	e := event{msg: msg}
	switch f := msg.(type) {
	case *koewire.SessionUpsert:
		prev := t.sessions[f.Session.ID]
		if prev != nil && f.Session.Rev <= prev.Rev {
			return e
		}
		s := f.Session
		t.sessions[s.ID] = &s
		e.prev, e.s = prev, &s
	case *koewire.SessionPatch:
		prev := t.sessions[f.SessionID]
		if prev == nil || f.Rev <= prev.Rev {
			return e
		}
		next := koewire.Patched(prev, f)
		t.sessions[f.SessionID] = next
		e.prev, e.s = prev, next
	case *koewire.SessionRemoved:
		delete(t.sessions, f.SessionID)
	case *koewire.ChatUpsert:
		key := f.Item.SessionID + "/" + f.Item.ID
		if prev, ok := t.items[key]; ok {
			if f.Item.Rev <= prev.Rev {
				return event{msg: msg, prevItem: &prev}
			}
			e.prevItem = &prev
		}
		t.items[key] = f.Item
	}
	return e
}

// connect serves the manager to a new in-memory client until the test ends.
func connect(t *testing.T, m *session.Manager) *client {
	t.Helper()
	conn, server := pipe(0)
	// Subscribed before the client copies the sessions: no event is missed.
	sub := m.Subscribe(session.SubscribeOptions{})
	c := &client{conn: conn, tr: newTracker(m)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = serveBus(ctx, m, sub, server)
	}()
	t.Cleanup(func() {
		cancel()
		conn.Close()
		<-done
	})
	return c
}

// client is the test's end of a pipe served by serveBus.
type client struct {
	conn    *pipeConn
	tr      *tracker
	backlog []event // read while waiting for an rpc_result
	nextID  int
}

// waitFor reads events until want returns true for one, failing after a
// timeout; it returns the events read.
func waitFor(t *testing.T, c *client, want func(event) bool) []event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var seen []event
	for {
		var e event
		if len(c.backlog) > 0 {
			e, c.backlog = c.backlog[0], c.backlog[1:]
		} else {
			f, err := c.conn.Recv(ctx)
			if err != nil {
				t.Fatalf("waiting: %v; seen %s", err, types(seen))
			}
			e = c.tr.apply(f.Msg)
		}
		seen = append(seen, e)
		if want(e) {
			return seen
		}
	}
}

// call sends an rpc and waits for its result, keeping the events read on the
// way for waitFor; an error result fails the test.
func call(t *testing.T, c *client, method string, params any) *koewire.RPCResult {
	t.Helper()
	c.nextID++
	id := strconv.Itoa(c.nextID)
	m, ok := koewire.ToMap(params)
	if !ok {
		t.Fatalf("%s: params %T", method, params)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := c.conn.Send(ctx, koewire.NewFrame(&koewire.RPC{ID: id, Method: method, Params: m})); err != nil {
		t.Fatal(err)
	}
	for {
		f, err := c.conn.Recv(ctx)
		if err != nil {
			t.Fatalf("waiting for the result of %s: %v", method, err)
		}
		if r, ok := f.Msg.(*koewire.RPCResult); ok && r.ID == id {
			if r.Error != nil {
				t.Fatalf("%s: %v", method, r.Error)
			}
			return r
		}
		c.backlog = append(c.backlog, c.tr.apply(f.Msg))
	}
}

// types lists what the events were, for failure messages.
func types(seen []event) string {
	var s []string
	for _, e := range seen {
		d := string(e.msg.MessageType())
		switch {
		case e.s != nil:
			d += fmt.Sprintf("(%s/%s)", e.s.Status, e.s.Activity)
		case e.item() != nil:
			d += "(" + string(e.item().Kind) + ")"
		}
		s = append(s, d)
	}
	return strings.Join(s, ",")
}

// busy tells whether the agent is in a turn.
func busy(s *koewire.Session) bool {
	return s.Activity == koewire.SessionActivityWorking || s.Activity == koewire.SessionActivityCompacting
}

// ready matches a session event that leaves the session running.
func ready(id string) func(event) bool {
	return func(e event) bool { return e.s != nil && e.s.ID == id && e.s.Status == koewire.SessionStatusRunning }
}

// isIdle matches a session event that leaves the session running, out of a
// turn and not waiting for a permission.
func isIdle(e event) bool {
	return e.s != nil && e.s.Status == koewire.SessionStatusRunning && !busy(e.s) &&
		e.s.Activity != koewire.SessionActivityWaitingPermission
}

// workStarted matches a session that goes into a turn.
func workStarted(e event) bool {
	return e.s != nil && e.s.Activity == koewire.SessionActivityWorking && e.prev != nil &&
		e.prev.Activity != koewire.SessionActivityWorking && e.prev.Activity != koewire.SessionActivityWaitingPermission &&
		e.prev.Activity != koewire.SessionActivityCompacting
}

// finished matches the end of a turn: a running session that goes from
// working (or compacting) to idle.
func finished(e event) bool {
	return e.s != nil && e.prev != nil && busy(e.prev) && e.s.Activity == koewire.SessionActivityIdle &&
		e.s.Status == koewire.SessionStatusRunning
}

// stopped matches a session event that leaves the session stopped.
func stopped(e event) bool { return e.s != nil && e.s.Status == koewire.SessionStatusStopped }

// newPermission matches a session that starts waiting on a permission
// prompt other than the one it had.
func newPermission(e event) bool {
	if e.s == nil || e.s.PendingPermission == nil {
		return false
	}
	if e.prev == nil || e.prev.PendingPermission == nil {
		return true
	}
	a, b := e.prev.PendingPermission, e.s.PendingPermission
	return strOf(a.ToolUseID) != strOf(b.ToolUseID) || a.Tool != b.Tool || a.Message.Text != b.Message.Text ||
		(a.Question == nil) != (b.Question == nil)
}

// waitingPermission matches a session event that leaves the session waiting
// on a permission prompt of tool.
func waitingPermission(tool string) func(event) bool {
	return func(e event) bool {
		return e.s != nil && e.s.Activity == koewire.SessionActivityWaitingPermission &&
			e.s.PendingPermission != nil && e.s.PendingPermission.Tool == tool
	}
}

// userDelivery matches the chat item of prompt messageID reaching delivery
// (received: it is new; delivered: it just became delivered).
func userDelivery(messageID string, delivery koewire.ChatUserDelivery) func(event) bool {
	return func(e event) bool {
		it := e.item()
		if it == nil || it.User == nil || it.ID != messageID || it.User.Delivery != delivery {
			return false
		}
		if delivery == koewire.ChatUserDeliveryReceived {
			return e.prevItem == nil
		}
		return e.prevItem == nil || e.prevItem.User == nil || e.prevItem.User.Delivery != delivery
	}
}

// reply matches an assistant chat item with text.
func reply(text string) func(event) bool {
	return func(e event) bool {
		it := e.item()
		return it != nil && it.Assistant != nil && it.Assistant.Text == text
	}
}

// hasReply tells whether a reply with text is among seen.
func hasReply(seen []event, text string) bool { return indexOf(seen, reply(text)) >= 0 }

// tool matches a tool chat item named name in state.
func tool(name string, state koewire.ChatToolState) func(event) bool {
	return func(e event) bool {
		it := e.item()
		return it != nil && it.Tool != nil && it.Tool.Name == name && it.Tool.State == state
	}
}

// permissionAnswered matches a permission chat item that gets its outcome.
func permissionAnswered(e event) bool {
	it := e.item()
	return it != nil && it.Permission != nil && it.Permission.Outcome != nil &&
		(e.prevItem == nil || e.prevItem.Permission == nil || e.prevItem.Permission.Outcome == nil)
}

// outcomes are the permission outcomes among seen.
func outcomes(seen []event) []koewire.ChatPermissionOutcome {
	var out []koewire.ChatPermissionOutcome
	for _, e := range seen {
		if permissionAnswered(e) {
			out = append(out, *e.item().Permission.Outcome)
		}
	}
	return out
}

// statusItem matches a new status chat item with code.
func statusItem(code koewire.ChatStatusCode) func(event) bool {
	return func(e event) bool {
		it := e.item()
		return it != nil && it.Status != nil && it.Status.Code == code && e.prevItem == nil
	}
}

// count is how many of seen match.
func count(seen []event, match func(event) bool) int {
	n := 0
	for _, e := range seen {
		if match(e) {
			n++
		}
	}
	return n
}

// indexOf is the position of the first event that matches, -1 if none.
func indexOf(seen []event, match func(event) bool) int {
	for i, e := range seen {
		if match(e) {
			return i
		}
	}
	return -1
}

func strOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (*busRPCConn) ResultBudget() int { return server.KoeWireMaxFrameBytes }
