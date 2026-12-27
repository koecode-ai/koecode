// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// doneSpawner records the slots closed, and whether the session's Done
// was already closed when each was.
type doneSpawner struct {
	slotSpawner
	s         *ServerSession
	afterDone bool
}

func (d *doneSpawner) Close(slot string) error {
	select {
	case <-d.s.Done():
		d.afterDone = true
	default:
	}
	return d.slotSpawner.Close(slot)
}

// fakeProc is a server's process (ServerProcess) whose exit the test
// decides. A process that runs and is killed exits with killedStatus; one
// already exiting (dying) keeps code. With held, the exit of a dying
// process is not observed until the test calls exit.
type fakeProc struct {
	mu       sync.Mutex
	code     int
	dying    bool
	held     bool
	exited   chan struct{}
	exitOnce sync.Once
	closed   atomic.Bool
	killed   chan struct{}
	killOnce sync.Once
}

func newFakeProc() *fakeProc {
	return &fakeProc{code: 3, exited: make(chan struct{}), killed: make(chan struct{})}
}

func (p *fakeProc) Exited() <-chan struct{} { return p.exited }

func (p *fakeProc) ExitCode() int {
	<-p.exited
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.code
}

func (p *fakeProc) Closed() bool { return p.closed.Load() }

func (p *fakeProc) Kill() {
	p.closed.Store(true)
	p.killOnce.Do(func() { close(p.killed) })
	p.mu.Lock()
	if !p.dying {
		p.code, p.dying = killedStatus, true
	}
	held := p.held
	p.mu.Unlock()
	if !held {
		p.exit()
	}
}

// exit ends the process by itself with its code (when nothing killed it
// first), or releases the observation of a held exit.
func (p *fakeProc) exit() {
	p.mu.Lock()
	p.dying = true
	p.mu.Unlock()
	p.exitOnce.Do(func() { close(p.exited) })
}

func (p *fakeProc) wasKilled() bool {
	select {
	case <-p.killed:
		return true
	default:
		return false
	}
}

// watchRig is a session with a turn open: a reply, a tool and a subagent,
// and the watch of its server.
type watchRig struct {
	s    *ServerSession
	sp   *doneSpawner
	turn *Turn[struct{}]
	proc *fakeProc
	lost chan struct{}
}

func newWatchRig() *watchRig {
	r := &watchRig{sp: &doneSpawner{}, turn: NewTurn[struct{}](16), proc: newFakeProc(), lost: make(chan struct{})}
	r.s = NewServerSession(provider.SessionConfig{Spawner: r.sp}, nil, nil)
	r.sp.s = r.s
	r.turn.Open("")
	r.turn.Replies.Begin("a")
	r.turn.Replies.Append("a", "Cut short")
	r.turn.StartTool("t1", "bash", nil, "", "", struct{}{})
	r.turn.Subagents.Start("sub", "")
	return r
}

func (r *watchRig) watch(retired <-chan struct{}) {
	r.s.WatchServer(ServerWatch{
		Agent:   "Agent",
		Proc:    r.proc,
		Lost:    r.lost,
		Retired: retired,
		End: func(failure provider.Event) []provider.Event {
			return r.turn.ServerEnded(nil, failure, provider.Event{Kind: provider.EvProcessingFinished})
		},
	})
}

// events are the events emitted so far.
func (r *watchRig) events() []provider.Event {
	var out []provider.Event
	for {
		select {
		case ev := <-r.s.Events():
			out = append(out, ev)
		default:
			return out
		}
	}
}

// labels are evs as endOf's labels, an error as its code.
func labels(evs []provider.Event) []string {
	out := endOf(evs)
	for i, ev := range evs {
		if ev.Kind == provider.EvFailed {
			out[i] = "failed:" + ev.Error.Code
		}
	}
	return out
}

func (r *watchRig) done() bool {
	select {
	case <-r.s.Done():
		return true
	default:
		return false
	}
}

// A server whose process ended by itself ends the turn with its exit
// status: the reply handed, the error, the tool failed, the subagent
// stopped, the turn's end; then Done. Its slot is the session's to close.
func TestWatchServerExited(t *testing.T) {
	r := newWatchRig()
	r.proc.exit()
	r.watch(nil)
	want := []string{"response:a", "failed:" + texts.CodeAgentServerExited, "tool_finished:t1", "subagent_stopped:sub", "processing_finished"}
	evs := r.events()
	if got := labels(evs); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	if got := evs[1].Error.Args["exit_code"]; got != int64(3) {
		t.Fatalf("exit status %v, want 3", got)
	}
	if !r.done() {
		t.Fatal("Done open")
	}
	if len(r.sp.closed) != 0 || r.proc.wasKilled() {
		t.Fatalf("slots closed %v (killed %v) for a server that exited", r.sp.closed, r.proc.wasKilled())
	}
}

// A connection that ended while the process runs is lost: the same end
// with agent_server_disconnected, then the server's slot is closed, then
// Done.
func TestWatchServerLost(t *testing.T) {
	r := newWatchRig()
	close(r.lost)
	r.watch(nil)
	evs := r.events()
	want := []string{"response:a", "failed:" + texts.CodeAgentServerDisconnected, "tool_finished:t1", "subagent_stopped:sub", "processing_finished"}
	if got := labels(evs); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	if got := evs[1].Error.Args["agent"]; got != "Agent" {
		t.Fatalf("the error names %v, want Agent", got)
	}
	if !r.proc.wasKilled() {
		t.Fatal("the server was not killed: its status cannot tell that it still ran")
	}
	if !slices.Equal(r.sp.closed, []string{ServerSlot}) || r.sp.afterDone {
		t.Fatalf("slots closed %v (after Done: %v), want the server's before Done", r.sp.closed, r.sp.afterDone)
	}
	if !r.done() {
		t.Fatal("Done open")
	}
}

// With no turn open, the lost connection is the error alone.
func TestWatchServerLostNoTurn(t *testing.T) {
	r := newWatchRig()
	r.turn.Reset()
	close(r.lost)
	r.watch(nil)
	if got, want := labels(r.events()), []string{"failed:" + texts.CodeAgentServerDisconnected}; !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

// A connection that ends with its process is the process's exit, not a
// lost connection, whichever is seen first.
func TestWatchServerConnectionEndsWithProcess(t *testing.T) {
	r := newWatchRig()
	close(r.lost)
	r.proc.exit()
	r.watch(nil)
	evs := r.events()
	if len(evs) < 2 || evs[1].Error.Code != texts.CodeAgentServerExited {
		t.Fatalf("events %v, want the exit", labels(evs))
	}
	if len(r.sp.closed) != 0 {
		t.Fatalf("slots closed %v", r.sp.closed)
	}
}

// A dying server whose connection's end is read before its exit is
// observed is reported with its own exit status, however long the
// observation of the exit takes: the connection's end kills it, which
// does not change the status of a process already exiting, and nothing is
// reported until its exit is seen.
func TestWatchServerDyingExitSeenLate(t *testing.T) {
	r := newWatchRig()
	r.proc.dying, r.proc.held = true, true
	watched := make(chan struct{})
	go func() {
		r.watch(nil)
		close(watched)
	}()
	close(r.lost)
	select {
	case <-r.proc.killed:
	case <-time.After(10 * time.Second):
		t.Fatal("the server was not killed once its connection ended")
	}
	if evs := r.events(); len(evs) != 0 || r.done() {
		t.Fatalf("reported %v (Done %v) before the server's exit was seen", labels(evs), r.done())
	}
	r.proc.exit()
	select {
	case <-watched:
	case <-time.After(10 * time.Second):
		t.Fatal("the watch did not end once the server's exit was seen")
	}
	evs := r.events()
	want := []string{"response:a", "failed:" + texts.CodeAgentServerExited, "tool_finished:t1", "subagent_stopped:sub", "processing_finished"}
	if got := labels(evs); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	if got := evs[1].Error; got.Args["exit_code"] != int64(3) {
		t.Fatalf("error %+v, want exit status 3", got)
	}
	if len(r.sp.closed) != 0 || !r.done() {
		t.Fatalf("slots closed %v, Done %v; want none and Done", r.sp.closed, r.done())
	}
}

// A server the engine closed, or one gone while the session closes, ends
// with no error.
func TestWatchServerClosed(t *testing.T) {
	r := newWatchRig()
	r.proc.closed.Store(true)
	r.proc.exit()
	r.watch(nil)
	if evs := r.events(); len(evs) != 0 {
		t.Fatalf("a closed server reported %v", labels(evs))
	}
	if !r.done() {
		t.Fatal("Done open")
	}

	// Closed by the engine, its connection's end read first: no kill.
	r = newWatchRig()
	r.proc.closed.Store(true)
	close(r.lost)
	r.watch(nil)
	if evs := r.events(); len(evs) != 0 || r.proc.wasKilled() || len(r.sp.closed) != 0 {
		t.Fatalf("a closed server reported %v, killed %v, slots closed %v", labels(evs), r.proc.wasKilled(), r.sp.closed)
	}
	if !r.done() {
		t.Fatal("Done open")
	}

	r = newWatchRig()
	go func() { _ = r.s.Shutdown(nil) }()
	<-r.s.Closing()
	close(r.lost)
	r.watch(nil)
	if len(r.sp.closed) != 0 {
		t.Fatalf("a closing session's watch closed %v", r.sp.closed)
	}
}

// A retired server's watch ends without a report and leaves Done open,
// whether the server was still running or ended after it was retired.
func TestWatchServerRetired(t *testing.T) {
	for _, ended := range []bool{false, true} {
		r := newWatchRig()
		retired := make(chan struct{})
		close(retired)
		if ended {
			r.proc.exit()
		}
		r.watch(retired)
		if r.done() {
			t.Fatalf("ended %v: Done closed for a retired server", ended)
		}
		if evs := r.events(); len(evs) != 0 {
			t.Fatalf("ended %v: a retired server reported %v", ended, labels(evs))
		}
	}
}

// A server whose connection is its own stdio (ACP, Codex over stdio)
// writes its final answer and exits at once: its exit is seen while what
// it wrote last is still handled. The watch waits until all of it was
// (Served): the answer ends the turn finished with the full reply, and the
// exit is reported after it, with no turn left to fail.
func TestWatchServerStdioWaitsForServed(t *testing.T) {
	r := newWatchRig()
	r.turn = NewTurn[struct{}](16)
	r.turn.Open("")
	r.turn.Replies.Begin("a")
	r.turn.Replies.Append("a", "The whole ")
	var mu sync.Mutex
	served := make(chan struct{})
	r.proc.exit()
	watched := make(chan struct{})
	go func() {
		r.s.WatchServer(ServerWatch{
			Agent:  "Agent",
			Proc:   r.proc,
			Served: served,
			End: func(failure provider.Event) []provider.Event {
				mu.Lock()
				defer mu.Unlock()
				return r.turn.ServerEnded(nil, failure, provider.Event{Kind: provider.EvProcessingFinished})
			},
		})
		close(watched)
	}()
	// The process exited; its last messages are still being handled.
	select {
	case <-watched:
		t.Fatalf("the watch acted before what the server wrote was handled: %v", labels(r.events()))
	case <-time.After(100 * time.Millisecond):
	}
	// The last messages: the rest of the reply, then the answer that ends
	// the turn. Then everything read was handled.
	mu.Lock()
	r.turn.Replies.Append("a", "reply.")
	for _, ev := range r.turn.End(nil, provider.Event{Kind: provider.EvProcessingFinished}) {
		r.s.Emit(ev)
	}
	mu.Unlock()
	close(served)
	select {
	case <-watched:
	case <-time.After(10 * time.Second):
		t.Fatal("the watch did not end once everything was handled")
	}
	evs := r.events()
	want := []string{"response:a", "processing_finished", "failed:" + texts.CodeAgentServerExited}
	if got := labels(evs); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	if evs[0].Text != "The whole reply." {
		t.Fatalf("reply %q, want the whole of it", evs[0].Text)
	}
	if !r.done() {
		t.Fatal("Done open")
	}
}
