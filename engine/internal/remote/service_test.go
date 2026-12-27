// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// stateWait bounds a test's wait for a state; reaching it is the test's
// pass, its expiry a failure.
const stateWait = 20 * time.Second

// tunnelEvent is one start begun, one start's node, or one close returned.
type tunnelEvent struct {
	kind string // "begin", "started", "closed"
	id   int    // the start's, for begin and started
	key  string // the node's key, for started and closed
}

// tunnelLog records the order of the starts of nodes and of their closes,
// over the real tailcatnet with the test relay.
type tunnelLog struct {
	mu     sync.Mutex
	events []tunnelEvent
	starts int
	// begun gets each start's number as it begins, opened each held
	// start's once its node is open.
	begun, opened chan int
	// hold, when it returns a channel for a start's number, keeps that
	// start's node from returning until the channel is closed.
	hold func(id int) <-chan struct{}
}

func (l *tunnelLog) add(e tunnelEvent) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
}

// install puts the log between s and tailcatnet.
func (l *tunnelLog) install(s *Service) {
	l.begun, l.opened = make(chan int, 16), make(chan int, 16)
	start, closeNode := s.start, s.closeNode
	s.start = func(p *tailcatnet.Selection, ctx context.Context, cfg tailcatnet.Config) (*tailcatnet.Node, error) {
		l.mu.Lock()
		l.starts++
		id := l.starts
		l.events = append(l.events, tunnelEvent{kind: "begin", id: id})
		l.mu.Unlock()
		l.begun <- id
		var held <-chan struct{}
		if l.hold != nil {
			held = l.hold(id)
		}
		if held != nil {
			// The start must still be open when its attempt is
			// cancelled: it starts on a context of its own.
			ctx = context.Background()
		}
		n, err := start(p, ctx, cfg)
		if err == nil {
			l.add(tunnelEvent{kind: "started", id: id, key: n.PublicKey().String()})
		}
		if held != nil {
			l.opened <- id
			<-held
		}
		return n, err
	}
	s.closeNode = func(n *tailcatnet.Node) {
		closeNode(n)
		l.add(tunnelEvent{kind: "closed", key: n.PublicKey().String()})
	}
}

// check fails t when a start began while a node with the key that start
// got was still open: two nodes with one node key.
func (l *tunnelLog) check(t *testing.T) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	keyOf := map[int]string{}
	for _, e := range l.events {
		if e.kind == "started" {
			keyOf[e.id] = e.key
		}
	}
	open := map[string]int{}
	for _, e := range l.events {
		switch e.kind {
		case "begin":
			if k := keyOf[e.id]; k != "" && open[k] > 0 {
				t.Errorf("start %d began while a node with its key was still open: %+v", e.id, l.events)
			}
		case "started":
			open[e.key]++
		case "closed":
			open[e.key]--
		}
	}
}

func (l *tunnelLog) closed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.events, tunnelEvent{kind: "closed", key: key})
}

// published records the remote.changed events.
type published struct {
	mu     sync.Mutex
	states []koewire.RemoteState
	last   *koewire.RemoteChanged
}

func (p *published) publish(m koewire.Message) {
	if c, ok := m.(*koewire.RemoteChanged); ok {
		p.mu.Lock()
		p.states = append(p.states, c.State)
		p.last = c
		p.mu.Unlock()
	}
}

func (p *published) has(state koewire.RemoteState) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Contains(p.states, state)
}

// acceptUntilClosed is a Serve that ends when its listener closes.
func acceptUntilClosed(l net.Listener, _ func(net.Addr) string, _ func(string) bool) error {
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		c.Close()
	}
}

// newTestService is a service with remote access turned on by the user
// (it runs with no device paired), over the test relay, with its tunnel
// log and its remote.changed. edit changes cfg first.
func newTestService(t *testing.T, edit func(*Config)) (*Service, *tunnelLog, *published) {
	t.Helper()
	pub := &published{}
	cfg := Config{
		ConfigDir: t.TempDir(),
		StateDir:  t.TempDir(),
		Port:      4100,
		Region:    derptest.Start(t, nil),
		Serve:     acceptUntilClosed,
		Publish:   pub.publish,
		RetryMin:  10 * time.Millisecond,
		RetryMax:  20 * time.Millisecond,
	}
	if edit != nil {
		edit(&cfg)
	}
	if err := SaveEnabled(cfg.ConfigDir, true); err != nil {
		t.Fatal(err)
	}
	s := New(cfg)
	log := &tunnelLog{}
	log.install(s)
	t.Cleanup(s.Close)
	return s, log, pub
}

// waitState waits until s is in state.
func waitState(t *testing.T, s *Service, state koewire.RemoteState) {
	t.Helper()
	deadline := time.After(stateWait)
	for {
		s.mu.Lock()
		cur, changed := s.state, s.changed
		s.mu.Unlock()
		if cur == state {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatalf("remote access is %s, not %s", cur, state)
		}
	}
}

// waitBlocked returns once the next start either began (begun) or waits
// for a close of its keys.
func waitBlocked(t *testing.T, log *tunnelLog, waiting <-chan struct{}) {
	t.Helper()
	select {
	case <-log.begun:
	case <-waiting:
	case <-time.After(stateWait):
		t.Fatal("no new start began nor waited")
	}
}

func nodeKey(t *testing.T, s *Service) string {
	t.Helper()
	n := s.Node()
	if n == nil {
		t.Fatal("no node")
	}
	return n.PublicKey().String()
}

// A tunnel that stops serving fails remote access, which starts a new one,
// instead of leaving it «running» with an address that leads nowhere.
func TestTunnelThatStopsServingFails(t *testing.T) {
	broke := make(chan struct{})
	serves := 0
	var mu sync.Mutex
	s, log, pub := newTestService(t, func(c *Config) {
		c.Serve = func(l net.Listener, keyOf func(net.Addr) string, admits func(string) bool) error {
			mu.Lock()
			serves++
			first := serves == 1
			mu.Unlock()
			if first {
				<-broke
				return errors.New("accept: the listener broke")
			}
			return acceptUntilClosed(l, keyOf, admits)
		}
	})
	s.Start()
	waitState(t, s, koewire.RemoteStateRunning)
	first := nodeKey(t, s)
	<-log.begun

	close(broke)
	waitState(t, s, koewire.RemoteStateFailed)
	st := s.Status()
	if st.Address != nil {
		t.Error("a failed tunnel still has an address")
	}
	if st.Reason == nil || st.Reason.Code != texts.CodeRemoteStartFailed {
		t.Errorf("reason = %+v, want %s", st.Reason, texts.CodeRemoteStartFailed)
	}
	if !pub.has(koewire.RemoteStateFailed) {
		t.Error("no remote.changed for the failure")
	}

	// A new start follows the retries, once the old node is closed.
	waitState(t, s, koewire.RemoteStateRunning)
	if !log.closed(first) {
		t.Error("the node that stopped serving was not closed")
	}
	if got := nodeKey(t, s); got != first {
		t.Errorf("the new node has another key: the keys must stay")
	}
	log.check(t)
}

// A stop the service asked for is never a failure: Serve's end
// after off, a rotation or the engine's stop.
func TestServiceStopIsNotAFailure(t *testing.T) {
	s, _, pub := newTestService(t, nil)
	s.Start()
	waitState(t, s, koewire.RemoteStateRunning)

	_, after, err := s.SetEnabled(false)
	if err != nil {
		t.Fatal(err)
	}
	after()
	if _, _, err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, koewire.RemoteStateRunning)

	_, after, err = s.Rotate(stateWait)
	if err != nil {
		t.Fatal(err)
	}
	after()
	waitState(t, s, koewire.RemoteStateRunning)

	// Close waits for the ends of the serving: each was judged by then.
	s.Close()
	if pub.has(koewire.RemoteStateFailed) {
		pub.mu.Lock()
		t.Errorf("a stop the service asked for was reported as failed: %v", pub.states)
		pub.mu.Unlock()
	}
	if st := s.Status().State; st != koewire.RemoteStateOff {
		t.Errorf("after Close the state is %s", st)
	}
}

// remote.set false returns the node's close to run after its answer; a
// remote.set true before then must not start a node with the same keys while
// the old one is still open.
func TestSetOffAndOnNeverOpenTwoNodesWithOneKey(t *testing.T) {
	s, log, _ := newTestService(t, nil)
	waiting := make(chan struct{}, 16)
	s.waitingForKeys = func() { waiting <- struct{}{} }
	s.Start()
	waitState(t, s, koewire.RemoteStateRunning)
	<-log.begun

	_, after, err := s.SetEnabled(false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	waitBlocked(t, log, waiting)
	after() // the answer of remote.set false was written
	waitState(t, s, koewire.RemoteStateRunning)
	log.check(t)
}

// A start cancelled while it ran (remote.set false during starting) may still
// finish and holds the keys until it closed what it got; a new start must not
// begin before.
func TestCancelledStartIsClosedBeforeTheNextOne(t *testing.T) {
	release := make(chan struct{})
	s, log, _ := newTestService(t, nil)
	log.hold = func(id int) <-chan struct{} {
		if id == 1 {
			return release
		}
		return nil
	}
	waiting := make(chan struct{}, 16)
	s.waitingForKeys = func() { waiting <- struct{}{} }
	s.Start()
	<-log.begun
	<-log.opened // the first start's node is open, and held

	for _, on := range []bool{false, true} {
		if _, _, err := s.SetEnabled(on); err != nil {
			t.Fatal(err)
		}
	}
	waitBlocked(t, log, waiting)
	close(release)
	waitState(t, s, koewire.RemoteStateRunning)
	log.check(t)
}

// The rule is per key: a rotation's new node, with new keys, starts while
// the old one waits for the answer to be written.
func TestRotationStartsTheNewNodeBeforeTheOldCloses(t *testing.T) {
	s, log, _ := newTestService(t, nil)
	s.Start()
	waitState(t, s, koewire.RemoteStateRunning)
	old := nodeKey(t, s)

	st, after, err := s.Rotate(stateWait)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != koewire.RemoteStateRunning || st.Address == nil {
		t.Fatalf("after the rotation remote access is %s", st.State)
	}
	if nodeKey(t, s) == old {
		t.Fatal("the rotation kept the node key")
	}
	if log.closed(old) {
		t.Fatal("the old node closed before the answer")
	}
	after()
	if !log.closed(old) {
		t.Fatal("the old node did not close after the answer")
	}
	log.check(t)
}

// The wait before a new start is the service's, not each attempt's: it grows
// across drops up to RetryMax, and only a tunnel that served for RetryMax or
// longer starts it again. A relay that takes the node and drops it at once
// would otherwise get a full start every RetryMin, forever.
func TestTunnelThatKeepsDroppingBacksOff(t *testing.T) {
	const drops = 6
	served := make(chan int, 16)
	release := make(chan struct{})
	var mu sync.Mutex
	serves := 0
	s, _, _ := newTestService(t, func(c *Config) {
		c.RetryMin, c.RetryMax = 10*time.Millisecond, 80*time.Millisecond
		c.Serve = func(l net.Listener, keyOf func(net.Addr) string, admits func(string) bool) error {
			mu.Lock()
			serves++
			n := serves
			mu.Unlock()
			served <- n
			switch {
			case n <= drops:
				return errors.New("the relay dropped the node")
			case n == drops+1:
				<-release
				return errors.New("the relay dropped the node after a while")
			}
			return acceptUntilClosed(l, keyOf, admits)
		}
	})
	var waits []time.Duration
	s.retrying = func(d time.Duration) {
		mu.Lock()
		waits = append(waits, d)
		mu.Unlock()
	}
	nextServe := func(want int) {
		t.Helper()
		select {
		case n := <-served:
			if n != want {
				t.Fatalf("serve %d, want %d", n, want)
			}
		case <-time.After(stateWait):
			t.Fatalf("serve %d never came", want)
		}
	}
	s.Start()
	for i := 1; i <= drops+1; i++ {
		nextServe(i)
	}
	ms := time.Millisecond
	mu.Lock()
	got := slices.Clone(waits)
	mu.Unlock()
	if want := []time.Duration{10 * ms, 20 * ms, 40 * ms, 80 * ms, 80 * ms, 80 * ms}; !slices.Equal(got, want) {
		t.Fatalf("waits after the drops = %v, want %v", got, want)
	}

	// A tunnel that served for RetryMax was well: its drop waits RetryMin.
	time.Sleep(80 * ms)
	close(release)
	nextServe(drops + 2)
	mu.Lock()
	last := waits[len(waits)-1]
	mu.Unlock()
	if last != 10*ms {
		t.Fatalf("the wait after a tunnel that served for RetryMax = %v, want %v", last, 10*ms)
	}
}

// AwaitAddress waits while remote access is starting: a pairing window
// opened without a TCP port gets the tunnel's address once it runs, and a
// wait whose context ends first gets none.
func TestAwaitAddressWaitsForTheStart(t *testing.T) {
	release := make(chan struct{})
	s, log, _ := newTestService(t, nil)
	log.hold = func(id int) <-chan struct{} {
		if id == 1 {
			return release
		}
		return nil
	}
	s.Start()
	<-log.begun
	waitState(t, s, koewire.RemoteStateStarting)

	short, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if a := s.AwaitAddress(short); a != "" {
		t.Fatalf("while starting, with the context ended: %q", a)
	}

	got := make(chan string, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), stateWait)
		defer cancel()
		got <- s.AwaitAddress(ctx)
	}()
	<-log.opened
	close(release)
	select {
	case a := <-got:
		if a == "" || a != s.Address() {
			t.Fatalf("once running: %q, the address is %q", a, s.Address())
		}
	case <-time.After(stateWait):
		t.Fatal("AwaitAddress did not return once the tunnel ran")
	}
}
