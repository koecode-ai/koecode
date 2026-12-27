// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"errors"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/platform"
)

// leader is what Process and Piped share: the program they started, as the
// root of a process tree of its own, reaped by them, and how that tree
// ends.
type leader struct {
	tree platform.Tree
	// root is tree as StartTree returned it: what finds the descendants
	// that left it (Detached).
	root  *platform.ProcTree
	grace time.Duration
	rec   Recorder
	// endDescendants: closing also ends the trees of the descendants that
	// left the leader's (Spec.EndDescendants; always for Piped).
	endDescendants bool

	exited   chan struct{} // closed once the leader is reaped
	done     chan struct{} // closed once the whole tree is gone
	exitCode int           // valid after exited

	closing atomic.Bool
	// killAt is when Close sends SIGKILL (unix ns), so that what outlives
	// the leader gets it at the same time.
	killAt atomic.Int64
	// The tree's ending runs once, by whichever comes first: the leader's
	// own exit (wait) or Close (stop). ended is made by the first and
	// closed once its platform.EndTrees returned, with endErr.
	endMu     sync.Mutex
	ended     chan struct{}
	endErr    error
	closeOnce sync.Once
	closeErr  error // what the first Close or Kill's stop returned
}

// admit is the platform.TreeSpec.Admit that records the tree's group with
// rec before its program can run, and takes the record back when the
// program could not start; nil without rec.
func admit(rec Recorder, label string) func(int) func() {
	if rec == nil {
		return nil
	}
	return func(pid int) func() {
		rec.Add(pid, label)
		return func() { rec.Remove(pid) }
	}
}

// newLeader is the leader of tree, whose group rec (when not nil) recorded
// before it ran (admit). spec.Tree, when set, stands for the tree.
func newLeader(tree *platform.ProcTree, spec Spec, rec Recorder, endDescendants bool) leader {
	var stand platform.Tree = tree
	if spec.Tree != nil {
		stand = spec.Tree(tree)
	}
	return leader{
		tree:           stand,
		root:           tree,
		grace:          spec.Grace,
		rec:            rec,
		endDescendants: endDescendants,
		exited:         make(chan struct{}),
		done:           make(chan struct{}),
	}
}

// wait reaps the leader, then makes sure nothing else of its tree survives
// it (background jobs of a shell, tools the CLI started): on a natural exit
// the rest is ended now, with the grace period; after Close, it gets
// SIGKILL when Close would have sent it.
func (l *leader) wait(cmd *exec.Cmd) {
	l.exitCode = platform.ExitStatus(cmd.Wait())
	close(l.exited)
	killAt := time.Now().Add(l.grace)
	if l.closing.Load() {
		killAt = time.Unix(0, l.killAt.Load())
	}
	_ = l.endTrees(nil, killAt) // its error is endErr, which Close returns
	if l.rec != nil {
		l.rec.Remove(l.root.Pid())
	}
	close(l.done)
}

// endTrees ends the leader's tree with others (platform.EndTrees, Kill at
// killAt), unless its ending already began; then others end alone, while
// it goes on. It returns once the tree's ending is over, with its error
// joined with that of others.
func (l *leader) endTrees(others []*platform.ProcTree, killAt time.Time) error {
	l.endMu.Lock()
	first := l.ended == nil
	if first {
		l.ended = make(chan struct{})
	}
	ended := l.ended
	l.endMu.Unlock()
	if first {
		trees := []platform.Tree{l.tree}
		for _, t := range others {
			trees = append(trees, t)
		}
		l.endErr = platform.EndTrees(trees, killAt)
		close(ended)
		return l.endErr
	}
	var err error
	if len(others) > 0 {
		err = platform.EndTrees(others, killAt)
	}
	<-ended
	return errors.Join(l.endErr, err)
}

// stop ends the tree, as Close does, and returns once it is gone, with the
// error of its ending (platform.EndTrees: a tree still there after
// SIGKILL). The detached descendants (endDescendants) are found first,
// while the leader, their ancestor, still runs, and end alongside it; then
// release runs (it may make the leader exit: Piped closes its stdin).
// closing is set when the leader still runs (or always, with markExited):
// Closed reports it.
//
// With killFirst (Piped.Kill) a leader that still runs gets SIGKILL alone,
// and nothing else is sent or released until it is reaped, so its exit
// status shows the kill unless it was already exiting: on macOS a
// multithreaded program can still die of a signal sent just after SIGKILL
// (SIGTERM through its handler), or exit on its stdin's EOF. The rest of
// its group and session then get SIGTERM, and SIGKILL when the grace
// period that began with stop ends, as with Close.
func (l *leader) stop(markExited, killFirst bool, release func()) error {
	killAt := time.Now().Add(l.grace)
	l.killAt.Store(killAt.UnixNano())
	running := true
	select {
	case <-l.exited:
		running = false
		if markExited {
			l.closing.Store(true)
		}
	default:
		l.closing.Store(true)
	}
	var detached []*platform.ProcTree
	if l.endDescendants {
		detached = l.root.Detached()
	}
	if killFirst && running {
		l.root.KillRoot()
		<-l.exited
	}
	if release != nil {
		release()
	}
	err := l.endTrees(detached, killAt)
	<-l.done
	return err
}

// Pid is the leader's pid, which is also its process group and session id.
func (l *leader) Pid() int { return l.tree.Pid() }

// Exited is closed when the leader has exited and was reaped.
func (l *leader) Exited() <-chan struct{} { return l.exited }

// Done is closed when the whole tree (process group and session) is gone.
func (l *leader) Done() <-chan struct{} { return l.done }

// ExitCode is the leader's exit status (negative signal number when a
// signal killed it, -1 when unknown). Valid after Exited.
func (l *leader) ExitCode() int {
	<-l.exited
	return l.exitCode
}
