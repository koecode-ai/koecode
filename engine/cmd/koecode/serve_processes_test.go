// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/processes"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/wire/koewire"
)

// The engine's clean stop ends the project processes, within the stop's
// time.
func TestServeStopEndsProjectProcesses(t *testing.T) {
	r := startServe(t, script.Script{})
	root := r.cwd
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.engine.procs.Define(proj.ID, processes.Input{Name: "Web", Command: "sleep 300"})
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := r.engine.procs.Start(proj.ID, d.Process.ID)
	if err != nil || run.PID == nil {
		t.Fatalf("start %+v %v", run, err)
	}
	pid := int(*run.PID)
	testutil.Eventually(t, "the process running", 5*time.Second, func() bool { return procs.Running(pid) })

	start := time.Now()
	close(r.stop)
	select {
	case code := <-r.done:
		if code != 0 {
			t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
		}
	case <-time.After(serveStopTimeout + 5*time.Second):
		t.Fatal("serve did not stop")
	}
	procs.WaitExited(t, time.Second, pid)
	if took := time.Since(start); took > serveStopTimeout {
		t.Errorf("stop took %v", took)
	}
}
