// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// The rpcs that end the engine (a forced update that installs a version, a
// forced restart, engine.shutdown) ask for the exit once their answer is
// written, never while it is only queued; and when the connection closes
// before the write, the engine exits all the same.

// exitCase is one rpc that ends the engine.
type exitCase struct {
	name string
	// start is an engine on which call ends it with code.
	start func(t *testing.T) *serveRun
	call  *koewire.RPC
	as    *rpc.Principal
	code  int
}

func exitCases() []exitCase {
	force := true
	return []exitCase{
		{
			name: "update_apply force",
			start: func(t *testing.T) *serveRun {
				site := newUpdateSite(t)
				site.publish("stable", "0.5.0")
				r, _ := startUpdateEngine(t, site, script.Script{}, "0.4.0", false)
				return r
			},
			call: &koewire.RPC{ID: "apply", Method: koewire.MethodEngineUpdateApply, Params: map[string]any{"force": force}},
			as:   rpctest.Principal(rpc.RoleCLI),
			code: exitRestart,
		},
		{
			name: "restart_when_idle force",
			start: func(t *testing.T) *serveRun {
				r, _ := startUpdateEngine(t, newUpdateSite(t), script.Script{}, "0.4.0", false)
				return r
			},
			call: &koewire.RPC{ID: "restart", Method: koewire.MethodEngineRestartWhenIdle, Params: map[string]any{"force": force}},
			as:   rpctest.Principal(rpc.RoleCLI),
			code: exitRestart,
		},
		{
			name:  "shutdown",
			start: func(t *testing.T) *serveRun { return startServe(t, script.Script{}) },
			call:  &koewire.RPC{ID: "shutdown", Method: koewire.MethodEngineShutdown, Params: map[string]any{}},
			as:    rpctest.Principal(rpc.RoleMacApp),
			code:  0,
		},
	}
}

// noExit checks that nothing asks r to exit while the answer is held, for
// heldWindow.
func (r *serveRun) noExit(t *testing.T, what string) {
	t.Helper()
	select {
	case code := <-r.exiting:
		t.Fatalf("%s: the engine was asked to exit (%d) while the answer was not written", what, code)
	case <-time.After(heldWindow):
	}
}

// exitAsked waits until r is asked to exit, and checks the code.
func (r *serveRun) exitAsked(t *testing.T, what string, want int) {
	t.Helper()
	select {
	case code := <-r.exiting:
		if code != want {
			t.Fatalf("%s: the engine was asked to exit with %d, want %d", what, code, want)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("%s: the engine was never asked to exit:\n%s", what, r.stderr.String())
	}
}

// TestEngineExitsOnceTheAnswerIsWritten: with the answer's write held, the
// engine does not exit; once it is written, it does.
func TestEngineExitsOnceTheAnswerIsWritten(t *testing.T) {
	for _, tc := range exitCases() {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.start(t)
			c := rpctest.NewHeldConn(t)
			r.engine.srv.Registry().Dispatch(c, tc.as, tc.call)
			if res := c.Next(t); res.Error != nil {
				t.Fatalf("%s: %+v", tc.name, res.Error)
			}
			written := c.Held(t)
			r.noExit(t, tc.name)
			written <- true
			r.exitAsked(t, tc.name, tc.code)
			// The client goes, as it does once it read the answer.
			c.Close()
			if code := r.waitExit(t, 20*time.Second); code != tc.code {
				t.Fatalf("serve ended with %d, want %d:\n%s", code, tc.code, r.stderr.String())
			}
		})
	}
}

// TestEngineExitsWhenTheAnswerIsNotWritten: the connection closes before
// the answer is written; the engine exits all the same.
func TestEngineExitsWhenTheAnswerIsNotWritten(t *testing.T) {
	for _, tc := range exitCases() {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.start(t)
			c := rpctest.NewHeldConn(t)
			r.engine.srv.Registry().Dispatch(c, tc.as, tc.call)
			if res := c.Next(t); res.Error != nil {
				t.Fatalf("%s: %+v", tc.name, res.Error)
			}
			written := c.Held(t)
			c.Close()
			written <- false
			r.exitAsked(t, tc.name, tc.code)
			if code := r.waitExit(t, 20*time.Second); code != tc.code {
				t.Fatalf("serve ended with %d, want %d:\n%s", code, tc.code, r.stderr.String())
			}
		})
	}
}
