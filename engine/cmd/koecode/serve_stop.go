// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"time"

	"koecode.ai/engine/internal/session"
)

// stopKind is why the engine's closers run: a stop asked for (a signal,
// engine.shutdown, an update or a restart) or a start that failed. Only a
// stop asked for tells the clients the engine is going away and leaves the
// sessions' open marks for the next start (ForgetOpen, restartMarker).
type stopKind int

const (
	stopFailedStart stopKind = iota
	stopAsked
)

// stoppingReason goes in the close of every connection on a stop asked for.
const stoppingReason = "The engine is shutting down"

// tunnelGoodbye bounds the wait for the clients through remote access to
// answer that close: one that is gone never does.
const tunnelGoodbye = 2 * time.Second

// stopping is what each closer gets: why the engine stops, when it began
// and the deadline of the whole stop (serveStopTimeout).
type stopping struct {
	kind    stopKind
	started time.Time
	ctx     context.Context
}

// closer is one named step of the engine's teardown.
type closer struct {
	name  string
	close func(s stopping)
}

// onStop registers a closer. Each phase of startEngine registers its own
// as it opens what they close, and stop runs them last first: a clean stop
// and a start that failed half way walk the same list.
func (e *engine) onStop(name string, close func(s stopping)) {
	e.closers = append(e.closers, closer{name: name, close: close})
}

// stop is the engine's one teardown: every closer registered, last
// first, within serveStopTimeout. A clean stop accepts no new connections,
// tells the clients with a going-away close and closes the sessions and the
// project processes. Each step is logged (debug) by name.
func (e *engine) stop(kind stopKind) {
	ctx, cancel := context.WithTimeout(context.Background(), serveStopTimeout)
	defer cancel()
	s := stopping{kind: kind, started: time.Now(), ctx: ctx}
	for i := len(e.closers) - 1; i >= 0; i-- {
		c := e.closers[i]
		if e.log != nil {
			e.log.Debug("stop step", "step", c.name)
		}
		c.close(s)
	}
	e.closers = nil
}

// drain is the stop's one concurrent step, registered first when the
// services start (startServices): the server's connections close (going away on
// a clean stop) while the project processes, the plan agents and the
// sessions stop; then the plan agents' ends finish writing.
func (e *engine) drain(s stopping) {
	// The sessions the stop closes block no one by their plans.
	e.runs.StopNeeds()
	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		reason := ""
		if s.kind == stopAsked {
			reason = stoppingReason
		}
		// Once the connections are closing, the turn gate lets go of what
		// it holds: a held session.send ends unanswered, and nothing held
		// starts a turn on the way out.
		_ = e.srv.ShutdownThen(reason, e.gate.Close)
	}()
	procsDone := e.shutdownProcesses(s.ctx)
	agentsDone := e.closePlanAgents(s.ctx)
	if err := e.mgr.Shutdown(s.ctx); err != nil {
		var late *session.StopTimeoutError
		if errors.As(err, &late) {
			e.log.Warn("sessions did not stop before the deadline", "sessions", late.Sessions)
		}
		e.log.Warn("sessions did not close cleanly", "err", err)
	}
	if s.kind == stopAsked {
		// «Quit and stop sessions» (engine.shutdown): the user
		// stopped them, so the next start does not reopen them.
		if e.shutdownAsked.Load() {
			e.mgr.ForgetOpen()
		} else if e.restarting.Load() {
			e.markRestart()
		}
	}
	<-procsDone
	<-agentsDone
	// A stopped plan agent's end still writes its usage in the plan's file:
	// nothing may write the data folder once serve returns.
	if !e.runs.WaitAgentEnds(s.ctx) {
		e.log.Warn("plan agents' ends still running at the deadline")
	}
	select {
	case <-srvDone:
	case <-s.ctx.Done():
		e.log.Warn("connections still closing at the deadline")
	}
}

// shutdownProcesses closes the project processes, alongside the sessions,
// and its channel is closed once they ended or ctx did.
func (e *engine) shutdownProcesses(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := e.procs.Shutdown(ctx); err != nil {
			e.log.Warn("project processes did not close cleanly", "err", err)
		}
	}()
	return done
}

// closeLog closes the log and then releases the engine's lock: the last
// step of a stop, since nothing writes the data folder afterwards.
func (e *engine) closeLog(s stopping) {
	if e.log != nil && s.kind == stopAsked {
		e.log.Info("engine stopped", "took", time.Since(s.started).Round(time.Millisecond).String())
	}
	if e.logFile != nil {
		_ = e.logFile.Close()
	}
	_ = e.lock.Unlock()
}
