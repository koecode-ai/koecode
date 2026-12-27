// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package watch holds the watches that connections ask for (git.watch,
// files.watch) and their system observers:
//
//   - One system observer (an fswatch.Watch) per Target, by its key,
//     whatever the number of scopes, connections and watches on it.
//   - Above it, a count per (connection, scope, name): the observer stops
//     when no count is left. A connection's counts go when it closes
//     (context.AfterFunc on Call.Ctx), a scope's when its session or
//     project is removed, and all of them when the area closes.
//   - The relevant changes are grouped: each watched (scope, name) is told
//     once, 250 ms after the last change, or 1 s after the first pending
//     one, whichever comes first.
//
// What a target is, what is relevant in it and how a change is told are the
// area's: domain/git's repositories, domain/files' files.
package watch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/fswatch"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The grouping of changes: a burst is told QuietDelay after its last
// change, and never later than MaxDelay after its first.
const (
	QuietDelay = 250 * time.Millisecond
	MaxDelay   = time.Second
)

var (
	// ErrClosed: the area is closing (unavailable).
	ErrClosed = errors.New("the engine is stopping")
	// ErrTooMany: the connection already has Options.Limit watches
	// (unavailable).
	ErrTooMany = errors.New("the connection has too many watches")
	// ErrCannot: the system does not let the target be watched
	// (unavailable).
	ErrCannot = errors.New("cannot watch")
)

func init() {
	rpc.RegisterCode(ErrClosed, koewire.RPCErrorCodeUnavailable)
	rpc.RegisterCode(ErrTooMany, koewire.RPCErrorCodeUnavailable)
	rpc.RegisterCode(ErrCannot, koewire.RPCErrorCodeUnavailable)
}

// Bus is where the removals of sessions and projects come from
// (session.Manager).
type Bus interface {
	Subscribe(opts session.SubscribeOptions) *session.Subscription
}

// Options configure a Watches.
type Options struct {
	Log *slog.Logger
	// Bus is followed by FollowRemovals; nil: nothing is.
	Bus Bus
	// Resolver finds the scopes again after missed removals.
	Resolver workspace.Resolver
	// Changed tells one change of a watched (scope, name). It runs on the
	// observer's goroutine, with no lock held.
	Changed func(Change)
	// Limit is how many watches a connection may have; 0 is no limit.
	Limit int

	// Clock, NewFS and AfterFunc are the system's when nil; the tests move
	// or feed their own by hand (testutil/watchtest).
	Clock     Clock
	NewFS     func() FileWatcher
	AfterFunc func(ctx context.Context, f func()) (stop func() bool)
}

// Change is what Options.Changed gets.
type Change struct {
	Scope workspace.Scope
	// Name is what changed, as the watch named it.
	Name string
	// Conns are the connections with a watch on it.
	Conns []rpc.Conn
	Time  time.Time
	// Ended: the watch is over (Target.Renew failed), and this is its last
	// change. It is already dropped: a new one is another.
	Ended bool
}

// Target is what an observer watches.
type Target struct {
	Spec fswatch.Spec
	// Relevant reports whether a changed path counts; nil: all do. An
	// overflow always does.
	Relevant func(path string) bool
	// Renew looks at the target again after each burst, before it is told.
	// A Spec other than the one observed takes its place. An error means it
	// may no longer be watched: its watches are dropped, and then the burst is
	// told (Change.Ended), so that its clients look again. Nil: the target stays.
	Renew func() (spec fswatch.Spec, changed bool, err error)
}

// Watches holds an area's watches and their system observers.
type Watches struct {
	opts Options

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu     sync.Mutex
	fs     FileWatcher
	closed bool
	// targets are the observers, by key.
	targets map[string]*observed
	// holds are the counts, by (connection, scope, name).
	holds map[holdKey]int
	// conns are the connections with a count: how many, and the stop of
	// their release on close.
	conns map[string]*connHolds
}

// holdKey is one count: client is the connection (Principal.ClientID),
// scope the scope's key (scopeKey), name what it was watched as and key the
// observer's.
type holdKey struct {
	client, scope, name, key string
}

// useKey is a target as one scope names it: the scope's key and the name.
// Two names of one scope may be the same target.
type useKey struct {
	scope, name string
}

type connHolds struct {
	conn rpc.Conn
	n    int
	stop func() bool
}

// scopeKey names a scope in the counts: a watch made with a session_id is
// not the same as one made with that session's project_id.
func scopeKey(sc workspace.Scope) string {
	if sc.SessionID != "" {
		return "s:" + sc.SessionID
	}
	return "p:" + sc.ProjectID
}

// observed is a target with its observer.
type observed struct {
	key    string
	target Target
	w      Observer
	// uses are the scopes with a watch on it, by scope and name.
	uses map[useKey]*use
	done chan struct{}
}

// use is a scope watching a target under one name, and the sum of its
// counts.
type use struct {
	scope workspace.Scope
	name  string
	n     int
}

// New returns a Watches with none. It starts nothing.
func New(opts Options) *Watches {
	if opts.Log == nil {
		opts.Log = slog.New(slog.DiscardHandler)
	}
	if opts.Clock == nil {
		opts.Clock = systemClock{}
	}
	if opts.NewFS == nil {
		log := opts.Log
		opts.NewFS = func() FileWatcher { return systemFS{fswatch.New(fswatch.Options{Log: log})} }
	}
	if opts.AfterFunc == nil {
		opts.AfterFunc = context.AfterFunc
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Watches{
		opts:    opts,
		ctx:     ctx,
		cancel:  cancel,
		targets: map[string]*observed{},
		holds:   map[holdKey]int{},
		conns:   map[string]*connHolds{},
	}
}

// FollowRemovals follows the bus, when there is one, until Close: the
// watches of a session or project that is removed are dropped. A loop cut
// off for being behind loses no removal: the scopes that no longer resolve
// are dropped too. Nothing is subscribed before it is called.
func (h *Watches) FollowRemovals() {
	if h.opts.Bus == nil {
		return
	}
	h.wg.Go(session.Follow(h.ctx, h.opts.Bus, session.SubscribeOptions{}, h.event, h.sweep))
}

// clientOf is the connection a call came in on, for the counts.
func clientOf(c rpc.Call) string {
	if c.Principal == nil {
		return ""
	}
	return c.Principal.ClientID
}

// Watch adds one count of (c's connection, sc, name) on the target key and
// starts its observer, on what target gives, when it has none. It does not
// wait for the observer to register (a large tree registers in the
// background): it returns it for a caller that does. When c's connection
// ends, its counts go.
//
// sc is looked up again with the lock held: a session or project removed
// since the call resolved it has had its counts dropped already
// (ReleaseScope), and a count added after that would never go.
func (h *Watches) Watch(c rpc.Call, sc workspace.Scope, name, key string, target func() (Target, error)) (Observer, error) {
	client, sk := clientOf(c), scopeKey(sc)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrClosed
	}
	if err := h.gone(sc); err != nil {
		return nil, err
	}
	ch := h.conns[client]
	if ch != nil && h.opts.Limit > 0 && ch.n >= h.opts.Limit {
		return nil, ErrTooMany
	}
	ob := h.targets[key]
	if ob == nil {
		t, err := target()
		if err != nil {
			return nil, err
		}
		if ob, err = h.startLocked(key, t); err != nil {
			return nil, err
		}
	}
	h.holds[holdKey{client, sk, name, key}]++
	uk := useKey{sk, name}
	u := ob.uses[uk]
	if u == nil {
		u = &use{scope: sc, name: name}
		ob.uses[uk] = u
	}
	u.n++
	if ch == nil {
		ch = &connHolds{conn: c.Conn}
		h.conns[client] = ch
		if c.Ctx != nil {
			// Runs on its own goroutine, after this lock is released.
			ch.stop = h.opts.AfterFunc(c.Ctx, func() { h.releaseClient(client) })
		}
	}
	ch.n++
	return ob.w, nil
}

// Unwatch takes one count of (c's connection, sc, name) away; none is no
// error. key is the target name leads to now; when that is not the one the
// watch found (it is gone, say), the one it found is released.
func (h *Watches) Unwatch(c rpc.Call, sc workspace.Scope, name, key string) {
	sk := scopeKey(sc)
	h.mu.Lock()
	key, ok := h.keyOfLocked(useKey{sk, name}, key)
	var stop []*observed
	if ok {
		stop = h.dropLocked(holdKey{clientOf(c), sk, name, key}, 1)
	}
	h.mu.Unlock()
	stopAll(stop)
}

// keyOfLocked is the key of the target a scope watches as uk: key, or, when
// it is not that one now, the one the watch found.
func (h *Watches) keyOfLocked(uk useKey, key string) (string, bool) {
	if ob := h.targets[key]; ob != nil && ob.uses[uk] != nil {
		return key, true
	}
	for key, ob := range h.targets {
		if ob.uses[uk] != nil {
			return key, true
		}
	}
	return "", false
}

// releaseClient drops every count of a connection (it closed).
func (h *Watches) releaseClient(client string) {
	h.release(func(k holdKey) bool { return k.client == client })
}

// ReleaseScope drops every count of a scope (its session or project was
// removed).
func (h *Watches) ReleaseScope(sc workspace.Scope) { h.releaseScope(scopeKey(sc)) }

func (h *Watches) releaseScope(sk string) {
	h.release(func(k holdKey) bool { return k.scope == sk })
}

func (h *Watches) release(match func(holdKey) bool) {
	h.mu.Lock()
	var stop []*observed
	for k, n := range h.holds {
		if match(k) {
			stop = append(stop, h.dropLocked(k, n)...)
		}
	}
	h.mu.Unlock()
	stopAll(stop)
}

// dropLocked takes n counts from k (never below zero) and returns the
// observers left without a watch, already out of the table: the caller
// stops them once the lock is released.
func (h *Watches) dropLocked(k holdKey, n int) []*observed {
	have := h.holds[k]
	if have == 0 {
		return nil
	}
	n = min(n, have)
	if have -= n; have == 0 {
		delete(h.holds, k)
	} else {
		h.holds[k] = have
	}
	if ch := h.conns[k.client]; ch != nil {
		if ch.n -= n; ch.n <= 0 {
			if ch.stop != nil {
				ch.stop()
			}
			delete(h.conns, k.client)
		}
	}
	ob := h.targets[k.key]
	if ob == nil {
		return nil
	}
	uk := useKey{k.scope, k.name}
	if u := ob.uses[uk]; u != nil {
		if u.n -= n; u.n <= 0 {
			delete(ob.uses, uk)
		}
	}
	if len(ob.uses) > 0 {
		return nil
	}
	delete(h.targets, k.key)
	return []*observed{ob}
}

// stopAll stops observers and waits for their loops.
func stopAll(obs []*observed) {
	for _, ob := range obs {
		ob.w.Close()
		<-ob.done
	}
}

// startLocked starts the observer of the target t at key.
func (h *Watches) startLocked(key string, t Target) (*observed, error) {
	if h.fs == nil {
		h.fs = h.opts.NewFS()
	}
	w, err := h.fs.Watch(t.Spec)
	if err != nil {
		if errors.Is(err, fswatch.ErrClosed) {
			return nil, ErrClosed
		}
		return nil, fmt.Errorf("%w: %v", ErrCannot, err)
	}
	ob := &observed{key: key, target: t, w: w, uses: map[useKey]*use{}, done: make(chan struct{})}
	h.targets[key] = ob
	go h.loop(ob, w.Events())
	return ob, nil
}

// loop groups ob's relevant changes (events, its observer's) and tells
// them, until events is closed.
func (h *Watches) loop(ob *observed, events <-chan fswatch.Event) {
	defer close(ob.done)
	timer := h.opts.Clock.NewTimer()
	defer timer.Stop()
	var first time.Time
	pending := false
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			if !ev.Overflow && ob.target.Relevant != nil && !ob.target.Relevant(ev.Path) {
				continue
			}
			now := h.opts.Clock.Now()
			if !pending {
				pending, first = true, now
			}
			wait := min(QuietDelay, first.Add(MaxDelay).Sub(now))
			timer.Reset(max(wait, 0))
		case <-timer.C():
			pending = false
			var err error
			events, err = h.renew(ob, events)
			if err != nil {
				h.opts.Log.Debug("watch: the target may no longer be watched", "err", err)
				h.end(ob)
				return
			}
			h.fire(ob)
		}
	}
}

// renew looks at ob's target again (Target.Renew) and returns the events to
// follow: those of a new observer, already registered, when it is now
// another one. It runs on ob's loop.
func (h *Watches) renew(ob *observed, events <-chan fswatch.Event) (<-chan fswatch.Event, error) {
	if ob.target.Renew == nil {
		return events, nil
	}
	spec, changed, err := ob.target.Renew()
	if err != nil || !changed {
		return events, err
	}
	h.mu.Lock()
	if h.closed || h.targets[ob.key] != ob {
		h.mu.Unlock()
		return events, nil
	}
	w, err := h.fs.Watch(spec)
	if err != nil {
		h.mu.Unlock()
		return events, err
	}
	old := ob.w
	ob.w = w
	h.mu.Unlock()
	old.Close()
	<-w.Ready() // also closed by its Close
	return w.Events(), nil
}

// end forgets ob and its counts, from its own loop, and tells who had them.
// In this order: a client may watch again as soon as it is told.
func (h *Watches) end(ob *observed) {
	h.mu.Lock()
	changes := h.changesLocked(ob, true)
	if h.targets[ob.key] == ob {
		for k, n := range h.holds {
			if k.key == ob.key {
				h.dropLocked(k, n)
			}
		}
	}
	w := ob.w
	h.mu.Unlock()
	w.Close()
	h.tell(changes)
}

// fire tells one change per scope and name watching ob.
func (h *Watches) fire(ob *observed) {
	h.mu.Lock()
	changes := h.changesLocked(ob, false)
	h.mu.Unlock()
	h.tell(changes)
}

func (h *Watches) changesLocked(ob *observed, ended bool) []Change {
	if h.closed || h.targets[ob.key] != ob {
		return nil
	}
	changes := make([]Change, 0, len(ob.uses))
	for uk, u := range ob.uses {
		c := Change{Scope: u.scope, Name: u.name, Time: h.opts.Clock.Now(), Ended: ended}
		for k := range h.holds {
			if k.key == ob.key && k.scope == uk.scope && k.name == uk.name {
				c.Conns = append(c.Conns, h.conns[k.client].conn)
			}
		}
		changes = append(changes, c)
	}
	return changes
}

func (h *Watches) tell(changes []Change) {
	if h.opts.Changed == nil {
		return
	}
	for _, c := range changes {
		h.opts.Changed(c)
	}
}

// event drops the watches of the sessions and projects that are removed.
func (h *Watches) event(ev session.Event) {
	switch f := ev.Frame.(type) {
	case *koewire.SessionRemoved:
		h.ReleaseScope(workspace.Scope{SessionID: strings.ToLower(f.SessionID)})
	case *koewire.ProjectRemoved:
		h.ReleaseScope(workspace.Scope{ProjectID: strings.ToLower(f.ProjectID)})
	}
}

// sweep drops the watches of the scopes that no longer resolve.
func (h *Watches) sweep() {
	if h.opts.Resolver == nil {
		return
	}
	h.mu.Lock()
	gone := map[string]bool{}
	for _, ob := range h.targets {
		for uk, u := range ob.uses {
			if h.gone(u.scope) != nil {
				gone[uk.scope] = true
			}
		}
	}
	h.mu.Unlock()
	for sk := range gone {
		h.releaseScope(sk)
	}
}

// gone is the error of a scope whose session or project no longer exists
// (it was removed); nil while it does, or without a resolver. The session
// Manager forgets a session or project before it publishes its removal, so
// one that still resolves here is released by the removal still to come.
func (h *Watches) gone(sc workspace.Scope) error {
	if h.opts.Resolver == nil {
		return nil
	}
	var err error
	if sc.SessionID != "" {
		_, err = workspace.Resolve(h.opts.Resolver, &sc.SessionID, nil)
	} else {
		_, err = workspace.Resolve(h.opts.Resolver, nil, &sc.ProjectID)
	}
	if errors.Is(err, workspace.ErrUnknownSession) || errors.Is(err, workspace.ErrUnknownProject) {
		return err
	}
	return nil
}

// Observers is how many system observers are alive (for the tests).
func (h *Watches) Observers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.targets)
}

// Close stops every observer, the file watcher and the follow of the
// removals.
func (h *Watches) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	stop := make([]*observed, 0, len(h.targets))
	for _, ob := range h.targets {
		stop = append(stop, ob)
	}
	for _, ch := range h.conns {
		if ch.stop != nil {
			ch.stop()
		}
	}
	h.targets, h.holds, h.conns = map[string]*observed{}, map[holdKey]int{}, map[string]*connHolds{}
	fs := h.fs
	h.mu.Unlock()
	stopAll(stop)
	if fs != nil {
		fs.Close()
	}
	h.cancel()
	h.wg.Wait()
}
