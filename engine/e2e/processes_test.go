// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// Project processes: the life of a process through KoeWire against
// `koecode serve` (define, start, its output, stop, start again), and no
// process of a project left alive when the engine stops or when it is killed
// with SIGKILL and started again.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/wire/koewire"
)

// dialProcesses is a local client (the cli role).
func dialProcesses(t *testing.T, e *engine) *client.Conn {
	t.Helper()
	c, err := client.Dial(koewirectx(t), client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
	if err != nil {
		t.Fatalf("dial: %v\n%s", err, e.logs())
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// processRun is one run of the test's process: the pid of its shell and of
// a child that ignores SIGHUP, in the background.
type processRun struct{ shell, child int }

func (r processRun) pids() []int { return []int{r.shell, r.child} }

func TestE2EProjectProcess(t *testing.T) {
	e := startEngine(t, script.Script{})
	tmp := t.TempDir()
	childFile := filepath.Join(tmp, "child.pid")
	c := dialProcesses(t, e)

	project := call(t, c, koewire.RPCProjectCreate,
		&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: e.cwd}).Project.ID
	// A run prints hola and its folder, leaves a child that ignores SIGHUP
	// (as a tool started in the background may) and waits.
	command := fmt.Sprintf(`echo hola; pwd; (trap '' HUP; exec sleep 300) & echo $! > %s; exec sleep 300`, shellQuote(childFile))
	def := call(t, c, koewire.RPCProcessDefine,
		&koewire.ProcessDefineParams{ProjectID: project, Name: "web", Command: command, URL: ptr("http://localhost:4200")})
	if !def.Created || def.Process.State != koewire.ProjectProcessStateIdle || def.Process.ProjectID != project || len(def.Warnings) != 0 {
		t.Fatalf("process.define %+v", def)
	}
	id := def.Process.ID

	start := func() processRun {
		t.Helper()
		_ = os.Remove(childFile)
		res := call(t, c, koewire.RPCProcessStart,
			&koewire.ProcessStartParams{ProjectID: project, ProcessID: id})
		if res.Process.State != koewire.ProjectProcessStateRunning || res.Process.PID == nil || (res.AlreadyRunning != nil && *res.AlreadyRunning) {
			t.Fatalf("process.start %+v\n%s", res, e.logs())
		}
		return processRun{shell: int(*res.Process.PID), child: testutil.ReadPid(t, childFile, waitTimeout)}
	}
	// output waits until the plain-text output has n lines "hola" (one
	// per run: it is kept across the runs of an engine).
	output := func(n int) []string {
		t.Helper()
		deadline := time.Now().Add(waitTimeout)
		for {
			res := call(t, c, koewire.RPCProcessOutput,
				&koewire.ProcessOutputParams{ProjectID: project, ProcessID: id})
			if countLines(res.Lines, "hola") >= n {
				return res.Lines
			}
			if time.Now().After(deadline) {
				t.Fatalf("process.output %q, want %d lines hola", res.Lines, n)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	list := func(c *client.Conn) koewire.ProjectProcess {
		t.Helper()
		res := call(t, c, koewire.RPCProcessList, &koewire.ProcessListParams{ProjectID: &project})
		if len(res.Processes) != 1 || res.Processes[0].ID != id {
			t.Fatalf("process.list %+v", res.Processes)
		}
		return res.Processes[0]
	}

	// The first run: its output, and a stop that leaves nothing alive.
	run := start()
	if lines := output(1); !slices.ContainsFunc(lines, func(l string) bool { return strings.HasSuffix(l, filepath.Base(e.cwd)) }) {
		t.Errorf("output %q, want the project's folder %s", lines, e.cwd)
	}
	stopped := call(t, c, koewire.RPCProcessStop,
		&koewire.ProcessStopParams{ProjectID: project, ProcessID: id})
	if stopped.Process.State != koewire.ProjectProcessStateStopped {
		t.Errorf("process.stop %+v", stopped.Process)
	}
	waitGone(t, "after process.stop", run.pids()...)

	// A second run continues the output; the engine is then killed.
	run = start()
	output(2)
	e.srv.Proc.Kill(t)
	if !procs.Running(run.child) {
		t.Logf("the child that ignores SIGHUP did not outlive the killed engine")
	}

	// The next start ends what the dead engine left, and the definition is
	// there, idle.
	e.start(t)
	waitGone(t, "after the engine was killed and started again", run.pids()...)
	c = dialProcesses(t, e)
	if p := list(c); p.State != koewire.ProjectProcessStateIdle || p.PID != nil || p.Name != "web" || p.Command != command ||
		client.Deref(p.URL) != "http://localhost:4200" || p.CreatedAt != def.Process.CreatedAt {
		t.Errorf("after the restart %+v, defined %+v", p, def.Process)
	}

	// A run when the engine stops in order: nothing is left either.
	// The output is kept in memory: a new engine starts it again.
	run = start()
	output(1)
	if code := e.stop(t); code != 0 {
		t.Fatalf("the engine ended with %d:\n%s", code, e.logs())
	}
	waitGone(t, "after the engine stopped", run.pids()...)
}

func countLines(lines []string, s string) (n int) {
	for _, l := range lines {
		if l == s {
			n++
		}
	}
	return n
}

// waitGone waits for pids to end; those left are killed and the test fails.
func waitGone(t *testing.T, when string, pids ...int) {
	t.Helper()
	deadline := time.Now().Add(stopTimeout)
	for {
		var left []int
		for _, p := range pids {
			if procs.Running(p) {
				left = append(left, p)
			}
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			for _, p := range left {
				t.Errorf("process %d still running %s: %s", p, when, command(p))
				if proc, err := os.FindProcess(p); err == nil {
					_ = proc.Kill()
				}
			}
			t.FailNow()
		}
		time.Sleep(50 * time.Millisecond)
	}
}
