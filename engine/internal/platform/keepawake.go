// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"log/slog"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"time"
)

// KeepAwake keeps the machine from sleeping when idle while the plans'
// agents work, so a plan left running unattended does not stall: on
// macOS with `caffeinate -i -t 600`, renewed while the agents work, so it
// lapses at most 10 min after the engine dies (`-w <engine pid>` would tie
// it exactly, but watching the engine's pid breaks the local admission of
// the plan agents' processes); on Linux with `systemd-inhibit --what=idle`
// when it exists (Pdeathsig ends it with the engine), and otherwise a line
// in the log. It does not stop a laptop sleeping when its lid is closed;
// the agents' limits are awake time for that. On Windows it is no
// process: a thread of the engine holds SetThreadExecutionState
// (systemHold), which ends with the engine.
type KeepAwake struct {
	log *slog.Logger
	// command is the inhibitor's argv; nil when the system has none.
	command []string
	// hold keeps the machine awake from the engine itself, until release;
	// nil when the system needs an inhibitor process instead.
	hold func() (release func(), err error)

	mu      sync.Mutex
	active  bool
	cmd     *exec.Cmd
	done    chan struct{}
	release func()
}

// NewKeepAwake is the system's KeepAwake.
func NewKeepAwake(log *slog.Logger) *KeepAwake {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &KeepAwake{log: log, command: inhibitCommand(), hold: systemHold()}
}

// inhibitRenewal is how long one macOS inhibitor lasts; it is started
// again while the agents work.
const inhibitRenewal = 600

// inhibitCommand is the inhibitor of this system; nil when there is none.
func inhibitCommand() []string {
	switch runtime.GOOS {
	case "darwin":
		if p, err := exec.LookPath("caffeinate"); err == nil {
			return []string{p, "-i", "-t", strconv.Itoa(inhibitRenewal)}
		}
	case "linux":
		if p, err := exec.LookPath("systemd-inhibit"); err == nil {
			return []string{p, "--what=idle", "--who=KoeCode", "--why=plan agents working", "--mode=block", "sleep", "infinity"}
		}
	}
	return nil
}

// Set holds the machine awake (true) or lets it sleep again (false). It
// is idempotent: only a change starts or stops the inhibitor.
func (k *KeepAwake) Set(active bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if active == k.active {
		return
	}
	k.active = active
	if !active {
		k.stop()
		return
	}
	if k.hold != nil {
		release, err := k.hold()
		if err != nil {
			k.log.Warn("could not keep the machine awake", "err", err)
			return
		}
		k.release = release
		k.log.Debug("keeping the machine awake while plan agents work")
		return
	}
	if k.command == nil {
		k.log.Info("plan agents working; no inhibitor on this system to keep the machine awake")
		return
	}
	k.start()
}

// start runs the inhibitor; the caller holds k.mu.
func (k *KeepAwake) start() {
	cmd := exec.Command(k.command[0], k.command[1:]...)
	if _, err := StartTree(cmd, TreeSpec{}, nil); err != nil {
		k.log.Warn("could not keep the machine awake", "command", k.command[0], "err", err)
		return
	}
	k.log.Debug("keeping the machine awake while plan agents work", "command", k.command[0], "pid", cmd.Process.Pid)
	k.cmd = cmd
	started := time.Now()
	done := make(chan struct{})
	k.done = done
	go func() {
		err := cmd.Wait()
		close(done)
		k.mu.Lock()
		defer k.mu.Unlock()
		if k.cmd != cmd {
			return
		}
		k.cmd = nil
		// caffeinate's -t ran out: renewed. One that ended at once (no
		// permission, no session bus) is not retried.
		if k.active && err == nil && time.Since(started) >= time.Second {
			k.start()
			return
		}
		k.log.Warn("the inhibitor ended; the machine may sleep while plan agents work", "err", err)
	}()
}

// Active says the machine is held awake (an inhibitor running, or the
// engine's hold).
func (k *KeepAwake) Active() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.cmd != nil || k.release != nil
}

// Close lets the machine sleep again.
func (k *KeepAwake) Close() { k.Set(false) }

// stop ends the inhibitor or the hold; the caller holds k.mu.
func (k *KeepAwake) stop() {
	if release := k.release; release != nil {
		k.release = nil
		release()
		k.log.Info("the machine may sleep again: no plan agent works")
		return
	}
	cmd, done := k.cmd, k.done
	k.cmd = nil
	if cmd == nil {
		return
	}
	_ = cmd.Process.Kill()
	k.mu.Unlock()
	<-done
	k.mu.Lock()
	k.log.Info("the machine may sleep again: no plan agent works")
}
