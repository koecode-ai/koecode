// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"koecode.ai/engine/internal/platform"
)

// Ending the task (schtasks /End) ends `koecode service run` without a
// word: TerminateProcess, nothing it can handle. The engine ends with it,
// its job closed with its last handle, so a reinstall or an uninstall
// never leaves the old engine running beside a new one. The supervisor
// here is the test binary running Supervise, killed as the Task Scheduler
// kills it.
func TestEndingTheSupervisorEndsTheEngine(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(t.TempDir(), "engine.pid")
	supervisor := exec.Command(exe)
	supervisor.Env = platform.ReplaceEnv(os.Environ(), envSupervisor+"="+t.TempDir(), envHeldEngine+"="+pidFile)
	if err := supervisor.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = supervisor.Process.Kill(); _ = supervisor.Wait() })

	var pid int
	for deadline := time.Now().Add(30 * time.Second); ; {
		data, err := os.ReadFile(pidFile)
		if err == nil {
			if pid, err = strconv.Atoi(string(data)); err == nil {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the supervisor did not start the engine")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A handle that waits for the engine's end, taken while it runs: its
	// pid alone could be another process's by then.
	engine, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatalf("the engine (pid %d) does not run: %v", pid, err)
	}
	defer windows.CloseHandle(engine)
	if ev, _ := windows.WaitForSingleObject(engine, 0); ev != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("the engine ended before its supervisor (%d)", ev)
	}

	if err := supervisor.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = supervisor.Wait()
	if ev, err := windows.WaitForSingleObject(engine, 30_000); ev != windows.WAIT_OBJECT_0 {
		t.Fatalf("the engine still runs 30 s after its supervisor was ended (%d, %v)", ev, err)
	}
}
