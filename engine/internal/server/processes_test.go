// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/processes"
	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
)

// Project processes over KoeWire: the process.* methods and events.

// registerProcesses registers the processes on f's registry, as serve.go
// does, running the tests' shell (testshell) in a clean home.
func registerProcesses(t *testing.T, f *dispatchFixture) *processes.Service {
	t.Helper()
	home := t.TempDir()
	s, err := processes.Register(f.srv.Registry(), processes.Deps{
		Dir:         t.TempDir(),
		Host:        f.m.Host(),
		Projects:    f.m,
		Publisher:   f.m,
		Events:      f.m,
		Terminals:   f.d,
		Env:         testshell.Env(home),
		Shell:       testshell.Path(),
		StopTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.FollowRemovals()
	t.Cleanup(func() { _ = s.Shutdown(context.Background()) })
	return s
}

// processFixture is a dispatch fixture with the processes and a project.
func processFixture(t *testing.T) (*dispatchFixture, string) {
	t.Helper()
	f := newDispatchFixture(t, script.Script{})
	registerProcesses(t, f)
	root := f.cwd
	proj, err := f.m.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.m.Host().CloseOwner(context.Background(), host.ProjectOwner(proj.ID)) })
	return f, proj.ID
}

func call[P, R any](t *testing.T, c *testclient.KoeWire, m koewire.RPCMethod[P, R], params *P) *R {
	t.Helper()
	res := c.Call(m.Name(), params)
	if res.Error != nil {
		t.Fatalf("%s: %+v", m.Name(), res.Error)
	}
	r, err := m.ParseResult(res)
	if err != nil {
		t.Fatalf("%s: %v", m.Name(), err)
	}
	return r
}

func TestKoeWireProjectProcesses(t *testing.T) {
	f, projID := processFixture(t)
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	watcher := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	def := call(t, a, koewire.RPCProcessDefine, &koewire.ProcessDefineParams{ProjectID: projID, Name: "Web", Command: "echo hola; sleep 60"})
	id := def.Process.ID
	if !def.Created || def.Process.State != koewire.ProjectProcessStateIdle || id != strings.ToLower(id) {
		t.Fatalf("define %+v", def)
	}
	list := call(t, a, koewire.RPCProcessList, &koewire.ProcessListParams{})
	if len(list.Processes) != 1 || list.Processes[0].ID != id {
		t.Fatalf("list %+v", list)
	}
	start := call(t, a, koewire.RPCProcessStart, &koewire.ProcessStartParams{ProjectID: projID, ProcessID: id})
	if start.Process.State != koewire.ProjectProcessStateRunning || start.Process.PID == nil || start.AlreadyRunning != nil {
		t.Fatalf("start %+v", start)
	}
	pid := *start.Process.PID
	if o, ok := f.m.Host().OwnerOf(int(pid)); !ok || o != host.ProjectOwner(projID) {
		t.Errorf("OwnerOf(%d) = %v %v", pid, o, ok)
	}
	testutil.Eventually(t, "the output hola", 10*time.Second, func() bool {
		out := call(t, a, koewire.RPCProcessOutput, &koewire.ProcessOutputParams{ProjectID: projID, ProcessID: id})
		return slices.Contains(out.Lines, "hola")
	})
	again := call(t, a, koewire.RPCProcessStart, &koewire.ProcessStartParams{ProjectID: projID, ProcessID: id})
	if again.AlreadyRunning == nil || !*again.AlreadyRunning || *again.Process.PID != pid {
		t.Errorf("second start %+v", again)
	}
	stop := call(t, a, koewire.RPCProcessStop, &koewire.ProcessStopParams{ProjectID: projID, ProcessID: id})
	if stop.Process.State != koewire.ProjectProcessStateStopped || stop.Process.EndedAt == nil {
		t.Errorf("stop %+v", stop)
	}
	procs.WaitExited(t, time.Second, int(pid))
	restart := call(t, a, koewire.RPCProcessRestart, &koewire.ProcessRestartParams{ProjectID: projID, ProcessID: id})
	if restart.Process.State != koewire.ProjectProcessStateRunning {
		t.Errorf("restart %+v", restart)
	}
	call(t, a, koewire.RPCProcessRemove, &koewire.ProcessRemoveParams{ProjectID: projID, ProcessID: id})
	if list := call(t, a, koewire.RPCProcessList, &koewire.ProcessListParams{ProjectID: &projID}); len(list.Processes) != 0 {
		t.Errorf("list after remove %+v", list)
	}

	// Errors: rpc codes with English messages.
	for _, c := range []struct {
		method string
		params any
		code   koewire.RPCErrorCode
		text   string
	}{
		{koewire.MethodProcessStart, &koewire.ProcessStartParams{ProjectID: projID, ProcessID: id}, koewire.RPCErrorCodeNotFound, "no process"},
		{koewire.MethodProcessDefine, &koewire.ProcessDefineParams{ProjectID: projID, Name: " ", Command: "x"}, koewire.RPCErrorCodeInvalidParams, "name"},
		{koewire.MethodProcessList, &koewire.ProcessListParams{ProjectID: ptr("5e0b7a2c-1d3e-4f5a-8b6c-7d8e9f0a1b2c")}, koewire.RPCErrorCodeNotFound, "does not exist"},
	} {
		res := a.Call(c.method, c.params)
		if res.Error == nil || res.Error.Code != c.code || !strings.Contains(res.Error.Message, c.text) {
			t.Errorf("%s answered %+v, want %s", c.method, res.Error, c.code)
		}
	}

	// The watcher saw every change, by the project's topic, in order.
	var seen []string
	for !slices.Contains(seen, "removed") {
		f, _, err := watcher.Frame(ctxT(t))
		if err != nil {
			t.Fatalf("watcher after %v: %v", seen, err)
		}
		switch m := f.Msg.(type) {
		case *koewire.ProcessUpsert:
			if f.Seq == nil || m.Process.ProjectID != projID {
				t.Errorf("process.upsert %+v seq %v", m, f.Seq)
			}
			seen = append(seen, string(m.Process.State))
		case *koewire.ProcessRemoved:
			seen = append(seen, "removed")
		}
	}
	want := "idle running stopping stopped running stopping stopped removed"
	if got := strings.Join(seen, " "); got != want {
		t.Errorf("watcher saw %s, want %s", got, want)
	}
}

// Removing a project stops its processes and forgets them: each gets
// process.removed, its group is gone, and its terminal and definition are
// not_found; the project's file of definitions is deleted.
func TestKoeWireProjectRemovalStopsItsProcesses(t *testing.T) {
	f, projID := processFixture(t)
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	def := call(t, a, koewire.RPCProcessDefine, &koewire.ProcessDefineParams{ProjectID: projID, Name: "Web", Command: "echo hola; sleep 60"})
	id := def.Process.ID
	idle := call(t, a, koewire.RPCProcessDefine, &koewire.ProcessDefineParams{ProjectID: projID, Name: "Idle", Command: "true"})
	start := call(t, a, koewire.RPCProcessStart, &koewire.ProcessStartParams{ProjectID: projID, ProcessID: id})
	pid := int(*start.Process.PID)
	if res := a.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: processes.TerminalSlot}); res.Error != nil {
		t.Fatalf("terminal.subscribe: %+v", res.Error)
	}

	if err := f.m.DeleteProject(projID); err != nil {
		t.Fatal(err)
	}
	removed := map[string]bool{}
	for !removed[id] || !removed[idle.Process.ID] {
		fr, _, err := a.Frame(ctxT(t))
		if err != nil {
			t.Fatalf("waiting for process.removed (got %v): %v", removed, err)
		}
		if m, ok := fr.Msg.(*koewire.ProcessRemoved); ok && m.ProjectID == projID {
			removed[m.ProcessID] = true
		}
	}
	procs.WaitExited(t, 10*time.Second, pid)
	if res := a.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: processes.TerminalSlot}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Errorf("terminal.subscribe after the removal answered %+v, want not_found", res.Error)
	}
	if list := call(t, a, koewire.RPCProcessList, &koewire.ProcessListParams{}); len(list.Processes) != 0 {
		t.Errorf("process.list after the removal: %+v", list.Processes)
	}
}

// A process's terminal is terminal.* slot "process" with
// session_id = the process's id.
func TestKoeWireProcessTerminal(t *testing.T) {
	f, projID := processFixture(t)
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)

	eco := call(t, a, koewire.RPCProcessDefine, &koewire.ProcessDefineParams{ProjectID: projID, Name: "Eco",
		Command: testshell.Line(`echo listo; read l; echo "got:$l"; exit 3`, `echo listo; $l = Read-Host; echo "got:$l"; exit 3`)}).Process
	never := call(t, a, koewire.RPCProcessDefine, &koewire.ProcessDefineParams{ProjectID: projID, Name: "Nunca", Command: "sleep 60"}).Process
	subscribe := func(c *testclient.KoeWire, id string, drive bool) *koewire.RPCResult {
		return c.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: processes.TerminalSlot,
			Cols: ptr(int64(100)), Rows: ptr(int64(30)), Drive: ptr(drive)})
	}

	// A process that has not run, or an unknown id: not_found.
	for _, id := range []string{never.ID, "5e0b7a2c-1d3e-4f5a-8b6c-7d8e9f0a1b2c"} {
		if res := subscribe(a, id, false); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
			t.Errorf("subscribe to %s answered %+v", id, res)
		}
	}

	call(t, a, koewire.RPCProcessStart, &koewire.ProcessStartParams{ProjectID: projID, ProcessID: eco.ID})
	testutil.Eventually(t, "the output listo", 10*time.Second, func() bool {
		out := call(t, a, koewire.RPCProcessOutput, &koewire.ProcessOutputParams{ProjectID: projID, ProcessID: eco.ID})
		return slices.Contains(out.Lines, "listo")
	})

	// Both get the dump, then the same output; a drives. The
	// ids are case-insensitive, and the frames carry the one asked for.
	upper := strings.ToUpper(eco.ID)
	for _, c := range []struct {
		c     *testclient.KoeWire
		id    string
		drive bool
	}{{a, eco.ID, true}, {b, upper, false}} {
		r, err := koewire.RPCTerminalSubscribe.ParseResult(subscribe(c.c, c.id, c.drive))
		if err != nil {
			t.Fatalf("terminal.subscribe: %v", err)
		}
		if !strings.Contains(string(r.Buffer), "listo") {
			t.Errorf("dump %q", r.Buffer)
		}
	}
	// What is typed reaches the process through its PTY.
	a.SendKoeWire(&koewire.TerminalIn{SessionID: eco.ID, Slot: processes.TerminalSlot, Data: []byte("q\r")})

	type seen struct {
		out    string
		driver *koewire.TerminalDriver
		closed *koewire.TerminalClosed
	}
	watch := func(c *testclient.KoeWire, id string) seen {
		var s seen
		var out strings.Builder
		for s.closed == nil {
			fr, _, err := c.Frame(ctxT(t))
			if err != nil {
				t.Fatalf("waiting for the end (%q): %v", out.String(), err)
			}
			switch m := fr.Msg.(type) {
			case *koewire.TerminalOut:
				if m.SessionID != id || m.Slot != processes.TerminalSlot || fr.Seq != nil {
					t.Errorf("terminal.out %s/%s seq %v", m.SessionID, m.Slot, fr.Seq)
				}
				out.Write(m.Data)
			case *koewire.TerminalDriver:
				s.driver = m
			case *koewire.TerminalClosed:
				s.closed = m
			}
		}
		s.out = out.String()
		return s
	}
	// b subscribed after a, so it sees the end of what a sees: all of it
	// where a terminal's size takes no output, less a repaint where the
	// new driver's size makes one (ConPTY on Windows).
	sa, sb := watch(a, eco.ID), watch(b, upper)
	if !strings.Contains(sb.out, "got:q") || !strings.HasSuffix(sa.out, sb.out) {
		t.Errorf("the clients saw %q and %q", sa.out, sb.out)
	}
	for _, s := range []seen{sa, sb} {
		if s.driver == nil || s.driver.DriverClientID == nil || *s.driver.DriverClientID != a.Welcome.ClientID || s.driver.Cols != 100 {
			t.Errorf("terminal.driver %+v", s.driver)
		}
		if s.closed.Reason != koewire.TerminalClosedReasonExited {
			t.Errorf("terminal.closed %+v", s.closed)
		}
	}
	testutil.Eventually(t, "the process failed", 10*time.Second, func() bool {
		list := call(t, a, koewire.RPCProcessList, &koewire.ProcessListParams{ProjectID: &projID})
		return slices.ContainsFunc(list.Processes, func(p koewire.ProjectProcess) bool {
			return p.ID == eco.ID && p.State == koewire.ProjectProcessStateFailed && p.ExitCode != nil && *p.ExitCode == 3
		})
	})

	// After the end, a new subscriber gets the last screen and
	// the end, not an error; what it types goes nowhere.
	late := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	r, err := koewire.RPCTerminalSubscribe.ParseResult(subscribe(late, eco.ID, true))
	if err != nil {
		t.Fatalf("terminal.subscribe after the end: %v", err)
	}
	if !strings.Contains(string(r.Buffer), "got:q") {
		t.Errorf("last screen %q", r.Buffer)
	}
	closed, _ := testclient.ExpectKoeWire[koewire.TerminalClosed](t, late, nil)
	if closed.SessionID != eco.ID || closed.Reason != koewire.TerminalClosedReasonExited {
		t.Errorf("terminal.closed %+v", closed)
	}
	late.SendKoeWire(&koewire.TerminalIn{SessionID: eco.ID, Slot: processes.TerminalSlot, Data: []byte("x\r")})
	if res := late.Call(koewire.MethodTerminalClose, &koewire.TerminalCloseParams{SessionID: eco.ID, Slot: processes.TerminalSlot}); res.Error != nil {
		t.Errorf("terminal.close: %+v", res.Error)
	}
	// The connection is still there.
	call(t, late, koewire.RPCProcessList, &koewire.ProcessListParams{})
}
