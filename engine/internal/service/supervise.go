// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/platform"
)

// The Task Scheduler of Windows does not start a program again when it
// exits, whatever its status: «restart on failure» only covers a task that
// fails to start. Measured on Windows 11: a program that exits 75 under a
// task with RestartOnFailure (every minute, 3 times) ran once. So on
// Windows the task runs `koecode service run`, which supervises the engine
// as systemd's Restart=always and launchd's KeepAlive do: the engine exits
// 75 to have its update or restart applied, and comes back. The app's
// engine (`service run --embedded`) is supervised as its systemd unit's
// Restart=on-failure: an exit with status 0 (engine.shutdown) ends the
// supervision, and the task with it.

// RestartDelay is how long Supervise waits between an exit of the engine
// and its next start, as the systemd unit's RestartSec.
const RestartDelay = 2 * time.Second

// RunLockName is the file, in the engine's state folder, that Supervise
// holds while it runs: the scheduled task's Status reads it.
const RunLockName = "service.lock"

// runLockWait bounds Supervise's wait for its lock, which Status takes
// for an instant to read it.
const runLockWait = 5 * time.Second

// stopGrace is what the engine gets to exit when Supervise is asked to
// stop, before its tree is killed.
const stopGrace = 10 * time.Second

// ErrRunning is Supervise's error when another supervisor holds the lock.
var ErrRunning = errors.New("service: another «koecode service run» supervises this engine")

// RunSpec is the engine Supervise runs.
type RunSpec struct {
	// Mode is the engine's: ModeApp runs `serve --embedded` and starts it
	// again only after a failure.
	Mode Mode
	// Exe is the koecode binary, started from this path each time: after
	// an update it holds the new version.
	Exe string
	// Args follow "serve" (and EmbeddedFlag).
	Args []string
	// StateDir is the engine's state folder, where the lock goes.
	StateDir string
	// Log gets the engine's stdout and stderr, and a line for each start
	// and exit.
	Log io.Writer
	// Delay is the wait before a start again; RestartDelay when zero.
	Delay time.Duration
	// Grace is what the engine gets to exit when Supervise stops (on Unix,
	// after SIGTERM; Windows has no signal for a program without a
	// console, so it is killed after it); stopGrace when zero.
	Grace time.Duration
}

// Supervise runs `<Exe> serve <Args>` (`serve --embedded <Args>` for
// ModeApp), marked as supervised (SupervisedEnv) in an environment that is
// otherwise its own, and starts it again Delay after every exit, whatever
// its status (ModeApp: after an exit with a status other than 0; one with
// 0 returns nil), until ctx ends: then it ends the engine's tree (the
// engine gets Grace) and returns nil. The engine is
// a tree of its own (platform.StartTree): on Windows its job ends with the
// supervisor, so ending the task ends the engine. It holds RunLockName
// meanwhile, and fails with ErrRunning when another supervisor holds it.
func Supervise(ctx context.Context, spec RunSpec) error {
	if err := platform.EnsureDir(spec.StateDir); err != nil {
		return err
	}
	lock, err := platform.LockFileWithin(filepath.Join(spec.StateDir, RunLockName), runLockWait)
	if errors.Is(err, platform.ErrLockBusy) {
		return ErrRunning
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Unlock() }()
	delay, grace := spec.Delay, spec.Grace
	if delay <= 0 {
		delay = RestartDelay
	}
	if grace <= 0 {
		grace = stopGrace
	}
	env := platform.ReplaceEnv(os.Environ(), SupervisedEnv+"="+Label)
	for {
		cmd := exec.Command(spec.Exe, append([]string{"serve"}, spec.Mode.args(spec.Args)...)...)
		cmd.Env = env
		cmd.Stdout, cmd.Stderr = spec.Log, spec.Log
		tree, err := platform.StartTree(cmd, platform.TreeSpec{}, nil)
		if err != nil {
			logf(spec.Log, "could not start the engine: %v; trying again in %s", err, delay)
		} else {
			logf(spec.Log, "started the engine (pid %d)", tree.Pid())
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				if !spec.Mode.restarts(err) {
					logf(spec.Log, "the engine exited (%s): it stays stopped", exitText(err))
					return nil
				}
				logf(spec.Log, "the engine exited (%s); starting it again in %s", exitText(err), delay)
			case <-ctx.Done():
				_ = tree.Stop(grace)
				err := <-done
				logf(spec.Log, "stopped the engine (%s)", exitText(err))
				return nil
			}
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil
		}
	}
}

func logf(w io.Writer, format string, args ...any) {
	fmt.Fprintf(w, "%s service run: %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, args...))
}

func exitText(err error) string {
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return fmt.Sprintf("status %d", ee.ExitCode())
	}
	if err != nil {
		return err.Error()
	}
	return "status 0"
}

// RunActive reports whether a supervisor holds the lock in stateDir.
func RunActive(stateDir string) bool {
	lock, err := platform.LockFileWithin(filepath.Join(stateDir, RunLockName), 0)
	if errors.Is(err, platform.ErrLockBusy) {
		return true
	}
	if err == nil {
		_ = lock.Unlock()
	}
	return false
}
