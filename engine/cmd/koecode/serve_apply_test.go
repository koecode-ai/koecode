// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/service"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
)

// Applying an update and restarting from the clients and on the engine's
// own, against the engine run in the
// test process with a local manifest server, the test's key and short
// intervals.

// turnScript is a session whose every turn works for ms before it answers.
func turnScript(ms int) script.Script {
	return script.Script{Turns: [][]script.Step{{script.Sleep(ms), script.Say("Hecho"), script.Stop()}}}
}

// startUpdateEngine starts an engine of version 0.4.0, installed at exe,
// that checks site often; supervised says whether it runs under a service
// manager (service.SupervisedEnv, as its unit sets it).
func startUpdateEngine(t *testing.T, site *updateSite, sc script.Script, version string, supervised bool, more ...func(*updateHooks)) (r *serveRun, exe string) {
	t.Helper()
	exe = filepath.Join(t.TempDir(), "koecode")
	if err := os.WriteFile(exe, fakecli.Engine(t, version), 0o755); err != nil {
		t.Fatal(err)
	}
	r = startServeHooks(t, sc, func(h *serveHooks) {
		h.update = &updateHooks{
			exe: exe, version: version, key: site.pub,
			getenv: func(k string) string {
				switch k {
				case updater.BaseEnv:
					return site.srv.URL
				case service.SupervisedEnv:
					if supervised {
						return service.Label
					}
				}
				return ""
			},
			checkDelay: 50 * time.Millisecond, checkInterval: 100 * time.Millisecond,
		}
		for _, f := range more {
			f(h.update)
		}
	})
	return r, exe
}

// startTurn opens a session and sends it a prompt without waiting: its
// turn runs for as long as the script says.
func startTurn(t *testing.T, r *serveRun) string {
	t.Helper()
	ctx := testutil.Context(t, 30*time.Second)
	c, err := client.Dial(ctx, client.Options{Socket: r.sock, AppVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	proj, err := c.CreateProject(ctx, "Proyecto", r.cwd)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.CreateSession(ctx, koewire.SessionCreateParams{ProjectID: proj.ID}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendPrompt(ctx, s, "Trabaja", false, nil); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the turn", 10*time.Second, func() bool { return working(r, s.ID) })
	return s.ID
}

func working(r *serveRun, id string) bool {
	s, ok := r.engine.mgr.Session(id)
	return ok && s.Activity != koewire.SessionActivityIdle
}

func isBinary(t *testing.T, exe, version string) bool {
	t.Helper()
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	return string(got) == string(fakecli.Engine(t, version))
}

// waitExit waits for the engine to end on its own and returns its code.
func (r *serveRun) waitExit(t *testing.T, within time.Duration) int {
	t.Helper()
	select {
	case code := <-r.done:
		close(r.stop) // already ended: the cleanup has nothing to stop
		return code
	case <-time.After(within):
		t.Fatalf("the engine did not exit:\n%s", r.stderr.String())
	}
	return 0
}

// noRestartWhileBusy watches, until the engine exits, that it never swaps
// the binary or exits while the session's turn runs, and returns
// the exit code.
func (r *serveRun) noRestartWhileBusy(t *testing.T, exe, session string, within time.Duration) int {
	t.Helper()
	deadline := time.After(within)
	for {
		select {
		case code := <-r.done:
			close(r.stop)
			return code
		case <-deadline:
			t.Fatalf("the engine did not exit:\n%s", r.stderr.String())
		case <-time.After(5 * time.Millisecond):
		}
		// The binary first: swapped while the turn still runs is a fault.
		if !isBinary(t, exe, "0.4.0") && working(r, session) {
			t.Fatal("the binary was swapped with a turn running")
		}
	}
}

func applyUpdate(t *testing.T, c *testclient.KoeWire, force bool) (*koewire.EngineUpdateApplyResult, *koewire.RPCError) {
	t.Helper()
	res := c.Call(koewire.MethodEngineUpdateApply, &koewire.EngineUpdateApplyParams{Force: &force})
	if res.Error != nil {
		return nil, res.Error
	}
	out, err := koewire.RPCEngineUpdateApply.ParseResult(res)
	if err != nil {
		t.Fatal(err)
	}
	return out, nil
}

// TestServeUpdateAppliedWhenIdle: under a service manager, a newer version
// found by the periodic check waits while a turn runs, the status says so,
// and once the turn ends the engine applies it on its own and exits for
// the service manager: the new binary installed and its trial pending.
func TestServeUpdateAppliedWhenIdle(t *testing.T) {
	site := newUpdateSite(t)
	r, exe := startUpdateEngine(t, site, turnScript(1500), "0.4.0", true)
	c := r.dialLocal(t, "es")
	session := startTurn(t, r)

	site.publish("stable", "0.5.0")
	st := waitStatus(t, c, "waiting to be idle", func(st koewire.EngineUpdateStatusResult) bool {
		return st.Available != nil && st.WaitingIdle != nil && *st.WaitingIdle
	})
	if *st.Available != "0.5.0" || st.Applying != nil || st.RestartRequested != nil || st.Supervised == nil || !*st.Supervised {
		t.Fatalf("status while the turn runs: %+v", st)
	}
	if !working(r, session) || !isBinary(t, exe, "0.4.0") {
		t.Fatal("applied with the turn running")
	}

	if code := r.noRestartWhileBusy(t, exe, session, 20*time.Second); code != exitRestart {
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	}
	if !isBinary(t, exe, "0.5.0") {
		t.Fatal("0.5.0 not installed")
	}
	m, err := updater.ReadMarker(stateDir(t, r.data))
	if err != nil || m == nil || m.From != "0.4.0" || m.To != "0.5.0" {
		t.Fatalf("marker %+v, %v", m, err)
	}
	if out := r.stderr.String(); !strings.Contains(out, "Version 0.5.0 installed: the engine exits so the service manager starts it with it") {
		t.Errorf("exit message:\n%s", out)
	}
}

// TestServeUpdateForced: without a service manager the periodic check
// only tells (edge case «motor sin gestor de servicios»); a client forcing
// the update applies it at once with a turn running and the engine exits
// asking to be started again. Two forced requests at once: one
// applies, the other gets conflict (edge case «dos peticiones»).
func TestServeUpdateForced(t *testing.T) {
	site := newUpdateSite(t)
	site.publish("stable", "0.5.0")
	r, exe := startUpdateEngine(t, site, turnScript(10000), "0.4.0", false)
	c1 := r.dialLocal(t, "es")

	st := waitStatus(t, c1, "0.5.0 available", func(st koewire.EngineUpdateStatusResult) bool { return st.Available != nil })
	if st.Supervised != nil {
		t.Fatalf("supervised without a service manager: %+v", st)
	}
	time.Sleep(300 * time.Millisecond)
	if st = updateStatus(t, c1); st.WaitingIdle != nil || st.Applying != nil || site.downloadedBinary() || !isBinary(t, exe, "0.4.0") {
		t.Fatalf("applied on its own without a service manager: %+v", st)
	}

	session := startTurn(t, r)
	// Both at once, on connections whose answers are not written until
	// both came: the engine exits once the winner's answer is written.
	var (
		results [2]*koewire.EngineUpdateApplyResult
		errs    [2]*koewire.RPCError
		held    = [2]*rpctest.HeldConn{rpctest.NewHeldConn(t), rpctest.NewHeldConn(t)}
	)
	for i, c := range held {
		go r.engine.srv.Registry().Dispatch(c, rpctest.Principal(rpc.RoleCLI),
			&koewire.RPC{ID: fmt.Sprint("apply", i), Method: koewire.MethodEngineUpdateApply, Params: map[string]any{"force": true}})
	}
	for i, c := range held {
		res := c.Next(t)
		if errs[i] = res.Error; errs[i] == nil {
			out, err := koewire.RPCEngineUpdateApply.ParseResult(res)
			if err != nil {
				t.Fatal(err)
			}
			results[i] = out
		}
	}
	for _, c := range held {
		c.Held(t) <- true
		c.Close()
	}
	now, conflict := 0, 0
	for i := range 2 {
		switch {
		case errs[i] != nil && errs[i].Code == koewire.RPCErrorCodeConflict:
			conflict++
		case errs[i] == nil && results[i].Outcome == koewire.EngineUpdateOutcomeNow && results[i].Installed == "0.4.0" &&
			results[i].Available != nil && *results[i].Available == "0.5.0":
			now++
		default:
			t.Errorf("request %d: %+v %+v", i, results[i], errs[i])
		}
	}
	if now != 1 || conflict != 1 {
		t.Fatalf("%d applied, %d conflicts", now, conflict)
	}
	if !working(r, session) {
		t.Fatal("the turn was over: the force was not tested")
	}
	if code := r.waitExit(t, 20*time.Second); code != exitRestart {
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	}
	if !isBinary(t, exe, "0.5.0") {
		t.Fatal("0.5.0 not installed")
	}
	if out := r.stderr.String(); !strings.Contains(out, "Version 0.5.0 installed: the engine exits; start it again with «koecode serve»") {
		t.Errorf("exit message:\n%s", out)
	}
	if n := strings.Count(strings.Join(site.requested(), "\n"), "/releases/"); n != 1 {
		t.Errorf("the binary was downloaded %d times: %v", n, site.requested())
	}
}

// TestServeUpdateApplyTakesItsOwnCheck: under a service manager, the check
// of a client's engine.update_apply finds the newer version and tells the
// applier, whose own path applies a version found by a check. The applier
// looking right then leaves that version to the request: the client's
// apply is scheduled, not refused as a second apply, and the engine
// installs it once and exits.
func TestServeUpdateApplyTakesItsOwnCheck(t *testing.T) {
	site := newUpdateSite(t)
	r, exe := startUpdateEngine(t, site, script.Script{}, "0.4.0", true, func(u *updateHooks) {
		u.checkDelay, u.checkInterval = time.Hour, time.Hour
		u.checked = func(a *applier) { a.step(context.Background()) }
	})
	c := r.dialLocal(t, "en")
	site.publish("stable", "0.5.0")
	res, rerr := applyUpdate(t, c, false)
	if rerr != nil || res.Outcome != koewire.EngineUpdateOutcomeScheduled || res.Available == nil || *res.Available != "0.5.0" {
		t.Fatalf("update_apply: %+v %+v", res, rerr)
	}
	if code := r.waitExit(t, 20*time.Second); code != exitRestart {
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	}
	if !isBinary(t, exe, "0.5.0") {
		t.Fatal("0.5.0 not installed")
	}
	if n := strings.Count(strings.Join(site.requested(), "\n"), "/releases/"); n != 1 {
		t.Errorf("the binary was downloaded %d times: %v", n, site.requested())
	}
}

// TestServeUpdateApplyCheckLooksAgain: while the check of a client's
// engine.update_apply runs, the applier leaves the automatic update alone.
// When that check finds nothing newer and the periodic check found a
// version meanwhile, the applier looks again once the request's check is
// over and applies it, with no other change to wake it.
func TestServeUpdateApplyCheckLooksAgain(t *testing.T) {
	site := newUpdateSite(t)
	r, exe := startUpdateEngine(t, site, script.Script{}, "0.4.0", true, func(u *updateHooks) {
		u.checkDelay, u.checkInterval = time.Hour, time.Hour
		u.checked = func(a *applier) {
			// The periodic check, while the request's runs: it finds 0.5.0
			// and wakes the applier, which skips the automatic update.
			site.publish("stable", "0.5.0")
			if _, err := a.e.updates.Check(context.Background()); err != nil {
				t.Errorf("check: %v", err)
			}
			a.step(context.Background())
			// That wake-up is spent: only the end of the request's check
			// may wake the applier now.
			select {
			case <-a.kick:
			default:
			}
		}
	})
	c := r.dialLocal(t, "en")
	// The request's check finds the running version.
	site.publish("stable", "0.4.0")
	res, rerr := applyUpdate(t, c, false)
	if rerr != nil || res.Outcome != koewire.EngineUpdateOutcomeUpToDate {
		t.Fatalf("update_apply: %+v %+v", res, rerr)
	}
	if code := r.waitExit(t, 20*time.Second); code != exitRestart {
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	}
	if !isBinary(t, exe, "0.5.0") {
		t.Fatal("0.5.0 not installed")
	}
}

// TestServeRestartWhenIdle: a restart asked without force waits for the
// turn to end, the status says so, and then the engine exits for its
// service manager; with force it exits at once. The updater does
// not need to be on (a development build).
func TestServeRestartWhenIdle(t *testing.T) {
	t.Run("idle", func(t *testing.T) {
		site := newUpdateSite(t)
		r, exe := startUpdateEngine(t, site, turnScript(1500), "dev", true)
		c := r.dialLocal(t, "en")
		session := startTurn(t, r)
		res := c.Call(koewire.MethodEngineRestartWhenIdle, &koewire.EngineRestartWhenIdleParams{})
		if res.Error != nil {
			t.Fatal(res.Error)
		}
		if out, err := koewire.RPCEngineRestartWhenIdle.ParseResult(res); err != nil || out.Outcome != koewire.EngineUpdateOutcomeScheduled {
			t.Fatalf("restart_when_idle: %+v %v", out, err)
		}
		st := waitStatus(t, c, "a restart waiting", func(st koewire.EngineUpdateStatusResult) bool {
			return st.RestartRequested != nil && st.WaitingIdle != nil
		})
		if st.Disabled == nil || *st.Disabled != koewire.EngineUpdateDisabledDevBuild {
			t.Fatalf("status: %+v", st)
		}
		deadline := time.After(20 * time.Second)
		for done := false; !done; {
			select {
			case code := <-r.done:
				close(r.stop)
				if code != exitRestart {
					t.Fatalf("serve ended with %d", code)
				}
				done = true
			case <-deadline:
				t.Fatalf("no restart:\n%s", r.stderr.String())
			case <-time.After(5 * time.Millisecond):
				if working(r, session) && strings.Contains(r.stderr.String(), "Restart asked") {
					t.Fatal("restarted with the turn running")
				}
			}
		}
		if out := r.stderr.String(); !strings.Contains(out, "Restart asked: the engine exits so the service manager starts it again") || !isBinary(t, exe, "dev") {
			t.Errorf("exit:\n%s", out)
		}
	})
	t.Run("force", func(t *testing.T) {
		site := newUpdateSite(t)
		r, _ := startUpdateEngine(t, site, turnScript(10000), "0.4.0", false)
		c := r.dialLocal(t, "en")
		session := startTurn(t, r)
		// The forced answer is held: the engine exits once it is written.
		hc := rpctest.NewHeldConn(t)
		r.engine.srv.Registry().Dispatch(hc, rpctest.Principal(rpc.RoleCLI),
			&koewire.RPC{ID: "force", Method: koewire.MethodEngineRestartWhenIdle, Params: map[string]any{"force": true}})
		res := hc.Next(t)
		if res.Error != nil {
			t.Fatal(res.Error)
		}
		if out, err := koewire.RPCEngineRestartWhenIdle.ParseResult(res); err != nil || out.Outcome != koewire.EngineUpdateOutcomeNow {
			t.Fatalf("restart_when_idle force: %+v %v", out, err)
		}
		if !working(r, session) {
			t.Fatal("the turn was over: the force was not tested")
		}
		// A second request on the way out gets conflict.
		if r2 := c.Call(koewire.MethodEngineRestartWhenIdle, &koewire.EngineRestartWhenIdleParams{}); r2.Error == nil || r2.Error.Code != koewire.RPCErrorCodeConflict {
			t.Errorf("a second restart: %+v", r2)
		}
		hc.Held(t) <- true
		hc.Close()
		if code := r.waitExit(t, 20*time.Second); code != exitRestart {
			t.Fatalf("serve ended with %d", code)
		}
		if out := r.stderr.String(); !strings.Contains(out, "Restart asked: the engine exits; start it again with «koecode serve»") {
			t.Errorf("exit message:\n%s", out)
		}
	})
}

// TestUpdateCommandAsksTheEngine: `koecode update` with the engine running
// asks it to apply once idle and says so; `koecode update --now` makes it
// apply at once.
func TestUpdateCommandAsksTheEngine(t *testing.T) {
	site := newUpdateSite(t)
	r, exe := startUpdateEngine(t, site, turnScript(10000), "0.4.0", true)
	c := r.dialLocal(t, "en")
	session := startTurn(t, r)
	site.publish("stable", "0.5.0")

	code, out, errOut := r.cli(t, "update")
	if code != 0 || !strings.Contains(out, "Installed version: 0.4.0") ||
		!strings.Contains(out, "The engine will apply version 0.5.0 as soon as it is idle") {
		t.Fatalf("koecode update: %d\n%s\n%s", code, out, errOut)
	}
	waitStatus(t, c, "waiting to be idle", func(st koewire.EngineUpdateStatusResult) bool { return st.WaitingIdle != nil })
	if !isBinary(t, exe, "0.4.0") || !working(r, session) {
		t.Fatal("applied with the turn running")
	}

	code, out, errOut = r.cli(t, "update", "--now")
	if code != 0 || !strings.Contains(out, "The engine installed version 0.5.0 and restarts now") {
		t.Fatalf("koecode update --now: %d\n%s\n%s", code, out, errOut)
	}
	if code := r.waitExit(t, 20*time.Second); code != exitRestart {
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	}
	if !isBinary(t, exe, "0.5.0") {
		t.Fatal("0.5.0 not installed")
	}
}
