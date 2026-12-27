// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/wire/koewire"
)

// How the engine ends: engine.shutdown («Quit and stop sessions» in the Mac
// app) stops it for good and it exits with status 0; a restart or an update
// exits with exitRestart, so that a service manager that only restarts a
// failed engine (the Mac app's LaunchAgent, KeepAlive {SuccessfulExit:
// false}) starts it again and leaves it stopped after a shutdown. The headless engine's systemd unit
// (Restart=always) and LaunchAgent (KeepAlive true) start it again either
// way.

// exitRestart is the status the engine exits with to be started again,
// after engine.restart_when_idle or an update: EX_TEMPFAIL (sysexits.h).
const exitRestart = 75

var _ server.Shutdowner = (*engine)(nil)

// registerShutdown answers engine.shutdown on the engine's registry.
func (e *engine) registerShutdown() {
	server.RegisterShutdown(e.srv.Registry(), e)
}

// Shutdown is engine.shutdown: it answers at once and, once the answer is
// written (or the connection closed before it), asks serveCommand to stop
// the engine as a clean stop does and exit with 0. A turn running or a permission pending
// does not hold it back: the user asked. A pending restart or update gives
// way to it, and none can be asked any more.
func (e *engine) Shutdown(call rpc.Call) error {
	if !e.shutdownAsked.CompareAndSwap(false, true) {
		// On its way out already.
		return nil
	}
	e.log.Info("shutdown: a client asks to stop the engine", append([]any{"role", string(call.Principal.Role)}, holdersLog(e.busy())...)...)
	a := e.apply
	a.mu.Lock()
	a.exiting = true
	a.wantRestart, a.wantUpdate = false, false
	a.mu.Unlock()
	// Once the answer is written, or the connection closed first.
	call.AfterAnswer(func(*koewire.RPCResult, bool) { close(e.shutdownReq) })
	return nil
}
