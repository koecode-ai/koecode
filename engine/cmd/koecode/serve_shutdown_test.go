// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/wire/koewire"
)

// shutdown calls engine.shutdown on the engine as p, on a connection of its
// own that it closes after the answer (one left open would hold the
// registry while the engine stops).
func (r *serveRun) shutdown(t *testing.T, p *rpc.Principal) *koewire.RPCResult {
	t.Helper()
	return r.dispatch(t, p, koewire.MethodEngineShutdown)
}

// dispatch asks the engine's registry for method, without parameters, as
// p, on a connection of its own that the engine's stop does not close.
func (r *serveRun) dispatch(t *testing.T, p *rpc.Principal, method string) *koewire.RPCResult {
	t.Helper()
	c := rpctest.NewConn(t)
	defer c.Close()
	r.engine.srv.Registry().Dispatch(c, p, &koewire.RPC{ID: method, Method: method, Params: map[string]any{}})
	return c.Next(t)
}

// TestEngineShutdownByTheDesktopApp: on Linux, the desktop app, a local
// client of the user's outside every session that declares itself with
// the Koe-Client header, gets desktop_app and may «Quit and stop sessions»:
// the engine answers, logs who asked, and exits with 0. The same client
// without the header is a cli, refused.
func TestEngineShutdownByTheDesktopApp(t *testing.T) {
	old := platform.GrantsDesktopApp
	platform.GrantsDesktopApp = true
	t.Cleanup(func() { platform.GrantsDesktopApp = old })
	r := startServeAt(t, t.TempDir(), t.TempDir(), script.Script{}, nil)

	cli := r.dialKoeWire(t)
	if res := cli.Call(koewire.MethodEngineShutdown, &koewire.EngineShutdownParams{}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("engine.shutdown from a cli: %+v", res)
	}
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{Socket: r.sock,
		Header: http.Header{transport.HeaderClient: {transport.ClientDesktopApp}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	app := testclient.ConnectKoeWire(t, raw, true)
	if res := app.Call(koewire.MethodEngineShutdown, &koewire.EngineShutdownParams{}); res.Error != nil {
		t.Fatalf("engine.shutdown from the desktop app: %+v", res.Error)
	}
	if code := r.waitExit(t, 10*time.Second); code != 0 {
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	}
	log, err := os.ReadFile(r.engine.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "shutdown: a client asks to stop the engine") || !strings.Contains(string(log), `"role":"desktop_app"`) {
		t.Errorf("engine.log does not say the desktop app asked:\n%s", log)
	}
}

// TestEngineShutdownStopsForGood: «Quit and stop sessions». A cli or a
// device may not shut the engine down. mac_app may, with a turn running and
// a project process started: the rpc answers, the engine stops the session
// and the process (no process group of its own is left) and exits with 0
// in under 10 s. Started again, the session is there, stopped, with the
// same agent_session_id.
func TestEngineShutdownStopsForGood(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	sc := script.Script{Turns: [][]script.Step{{script.Sleep(60000), script.Say("Hecho"), script.Stop()}}}
	r := startServeAt(t, data, cwd, sc, nil)

	sessionID := startTurn(t, r)
	s, _ := r.engine.mgr.Session(sessionID)
	if s.ProjectID == nil {
		t.Fatalf("session without a project: %+v", s)
	}
	projectID := *s.ProjectID
	var agentID string
	testutil.Eventually(t, "the agent's session id", 10*time.Second, func() bool {
		s, _ := r.engine.mgr.Session(sessionID)
		if s.AgentSessionID != nil {
			agentID = *s.AgentSessionID
		}
		return agentID != ""
	})
	c := r.dialKoeWire(t)
	sleeper := rpctest.Decode[koewire.ProcessDefineResult](t, c.Call(koewire.MethodProcessDefine, &koewire.ProcessDefineParams{ProjectID: projectID, Name: "Sleeper", Command: "sleep 60"}))
	if res := c.Call(koewire.MethodProcessStart, &koewire.ProcessStartParams{ProjectID: projectID, ProcessID: sleeper.Process.ID}); res.Error != nil {
		t.Fatal(res.Error)
	}
	testutil.Eventually(t, "the process running", 10*time.Second, func() bool {
		procs := rpctest.Decode[koewire.ProcessListResult](t, c.Call(koewire.MethodProcessList, &koewire.ProcessListParams{ProjectID: &projectID})).Processes
		return len(procs) == 1 && procs[0].State == koewire.ProjectProcessStateRunning && procs[0].PID != nil
	})

	// Neither a cli (the real local socket) nor a device may.
	if res := c.Call(koewire.MethodEngineShutdown, &koewire.EngineShutdownParams{}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("engine.shutdown from the cli: %+v", res)
	}
	for _, p := range []*rpc.Principal{rpctest.Principal(rpc.RoleCLI), rpctest.TCP(rpctest.Principal(rpc.RoleDevice))} {
		if res := r.shutdown(t, p); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Fatalf("engine.shutdown as %s: %+v", p.Role, res)
		}
	}
	// Refused before the handler: nothing was asked, nor will be.
	if r.engine.shutdownAsked.Load() {
		t.Fatal("a refused engine.shutdown was taken")
	}
	select {
	case code := <-r.exiting:
		t.Fatalf("the engine was asked to exit with %d after a refused shutdown", code)
	default:
	}
	if !working(r, sessionID) {
		t.Fatal("the turn was over: the shutdown would not cut one")
	}

	// mac_app shuts it down with the turn running.
	groups := r.engine.host.Processes()
	if len(groups) < 2 {
		t.Fatalf("process groups before the shutdown: %+v (want the session's and the process's)", groups)
	}
	start := time.Now()
	if res := r.shutdown(t, rpctest.Principal(rpc.RoleMacApp)); res.Error != nil {
		t.Fatalf("engine.shutdown as mac_app: %+v", res.Error)
	} else if _, err := koewire.RPCEngineShutdown.ParseResult(res); err != nil {
		t.Fatal(err)
	}
	// On its way out, a restart is no longer taken. Asked of the registry:
	// the engine may already have closed the client's connection (on
	// Windows its sessions stop at once).
	if res := r.dispatch(t, rpctest.Principal(rpc.RoleCLI), koewire.MethodEngineRestartWhenIdle); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeConflict {
		t.Errorf("restart_when_idle after the shutdown: %+v", res)
	}
	code := r.waitExit(t, 10*time.Second)
	if took := time.Since(start); code != 0 || took >= 10*time.Second {
		t.Fatalf("serve ended with %d after %s:\n%s", code, took, r.stderr.String())
	}
	t.Logf("engine.shutdown: exited with %d in %s, %d process groups before it", code, time.Since(start).Round(time.Millisecond), len(groups))
	if out := r.stderr.String(); !strings.Contains(out, "Shutdown asked: the engine stops its sessions and exits") {
		t.Errorf("exit message:\n%s", out)
	}
	for _, g := range groups {
		if platform.GroupExists(g.PGID) {
			t.Errorf("process group %d (%s %s) still alive after the shutdown", g.PGID, g.Label, g.Slot)
		}
	}

	// Started again, the session is stopped, with its conversation.
	r2 := startServeAt(t, data, cwd, sc, nil)
	// Stopped by the user, it is not reopened.
	if rec, _ := r2.engine.mgr.Store().Session(sessionID); rec.Open {
		t.Error("the session is still open after engine.shutdown")
	}
	list := rpctest.Decode[koewire.SessionListResult](t, r2.dialKoeWire(t).Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
	var found bool
	for _, s := range list.Sessions {
		if !strings.EqualFold(s.ID, sessionID) {
			continue
		}
		found = true
		if s.Status != koewire.SessionStatusStopped || s.AgentSessionID == nil || *s.AgentSessionID != agentID {
			t.Errorf("session after the restart: %s", mustJSON(t, s))
		}
	}
	if !found {
		t.Fatalf("session %s not listed after the restart: %s", sessionID, mustJSON(t, list.Sessions))
	}
}

// cleanStopSteps are the steps of a clean stop, in order: the last
// registered by the start's phases first.
var cleanStopSteps = []string{
	"updates", "reopen", "tailcat", "tcp", "pairing", "plan-turns", "alerts", "voice-vocabulary", "tools", "local-pages", "messages",
	"delegation", "decisions", "wake", "plan-owners", "plans", "dispatcher", "session-mcp-files", "mcp-servers", "files", "git", "drain", "log",
}

// stopSteps are the steps of the last stop logged in logPath (the debug
// lines «stop step»), in order.
func stopSteps(t *testing.T, logPath string) []string {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		var l struct {
			Msg  string `json:"msg"`
			Step string `json:"step"`
		}
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		switch l.Msg {
		case "engine starting":
			steps = nil
		case "stop step":
			steps = append(steps, l.Step)
		}
	}
	return steps
}

// A clean stop walks the engine's one list of closers, last opened first.
func TestServeStopSteps(t *testing.T) {
	r := startServe(t, script.Script{})
	r.stopServe(t)
	if got := stopSteps(t, r.engine.logPath); !slices.Equal(got, cleanStopSteps) {
		t.Fatalf("stop steps:\n got %q\nwant %q", got, cleanStopSteps)
	}
}

// A start that fails when it listens on TCP walks the same list as a clean
// stop, from what it had opened: the TCP port, the pairing, the plans and
// the drain too.
func TestServeFailedStartStopSteps(t *testing.T) {
	r := startServe(t, script.Script{})
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	data := t.TempDir()
	sock := filepath.Join(testutil.SocketDir(t), "busy", SocketName)
	code, out := r.serveToEnd(t, data, "--debug", "--socket", sock, "--listen", busy.Addr().String())
	if code != 1 || !strings.Contains(out, addrInUse(t)) {
		t.Fatalf("serve on a busy port ended with %d:\n%s", code, out)
	}
	dirs, err := dataDirs(data, false)
	if err != nil {
		t.Fatal(err)
	}
	want := cleanStopSteps[slices.Index(cleanStopSteps, "tailcat"):]
	if got := stopSteps(t, filepath.Join(dirs.State, LogsDir, EngineLogName)); !slices.Equal(got, want) {
		t.Fatalf("failed start's steps:\n got %q\nwant %q", got, want)
	}
}
