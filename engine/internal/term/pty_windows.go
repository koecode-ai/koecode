// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"log/slog"
	"os/exec"
	"strconv"
	"sync"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/selfexe"
)

// paintsWholeScreen: a pseudoconsole starts its program by painting its
// whole screen (it clears it and puts each row in its place), so a screen
// that continues another's, or that showed something before its program,
// first moves what it shows into its history (screen.scrollOut).
const paintsWholeScreen = true

// winPTY is a pseudoconsole (ConPTY), Windows' PTY.
type winPTY struct {
	c    *platform.Console
	root int // the tree's root, attached to the console

	// mu guards the probe, never while it is asked (Canonical): Close
	// takes it and ends the probe, which ends a question waiting for its
	// answer.
	mu    sync.Mutex
	probe *platform.ConsoleProbe
	// restarted: a probe ended once and another was started; noProbe: the
	// probe could not start, ended twice, or the console closed. Canonical
	// is then false, as for a terminal that cannot be read.
	restarted bool
	noProbe   bool
}

// startTerminalTree starts cmd as the root of a tree, as spec says, in a
// new pseudoconsole of cols×rows (platform.TreeSpec.Console).
func startTerminalTree(cmd *exec.Cmd, spec platform.TreeSpec, cols, rows uint16) (*platform.ProcTree, ptyConn, error) {
	c, err := platform.NewConsole(cols, rows)
	if err != nil {
		return nil, nil, err
	}
	spec.Console = c
	tree, err := platform.StartTree(cmd, spec, nil)
	if err != nil {
		_ = c.Close()
		return nil, nil, err
	}
	return tree, &winPTY{c: c, root: tree.Pid()}, nil
}

func (p *winPTY) Read(b []byte) (int, error)  { return p.c.Read(b) }
func (p *winPTY) Write(b []byte) (int, error) { return p.c.Write(b) }

// Close ends the probe, then the console. mu is held only to take the
// probe: a Canonical waiting for the probe's answer does not hold Close
// (ending the probe ends that wait).
func (p *winPTY) Close() error {
	p.mu.Lock()
	probe := p.probe
	p.probe, p.noProbe = nil, true
	p.mu.Unlock()
	if probe != nil {
		probe.Close()
	}
	return p.c.Close()
}

// Resize sets the console's size; its programs get a
// WINDOW_BUFFER_SIZE_EVENT.
func (p *winPTY) Resize(cols, rows uint16) error { return p.c.Resize(cols, rows) }

func (p *winPTY) Size() (cols, rows uint16, err error) {
	cols, rows = p.c.Size()
	return cols, rows, nil
}

// Canonical reports whether the program in the console does not read its
// input now, Windows' canonical tty: the console's input is in line mode,
// or keys written to it wait unread in its queue. A write to the console
// returns only once the console took all of it into that queue
// (platform.Console.Write), so after a write returned the queue holds
// whatever of it the program has not read. The mode and the queue are
// read by a probe attached to the console (platform.ConsoleProbe, the
// engine's console-probe command), started the first time. So a writer
// that waits for Canonical to be false before each piece (Claude Code's
// typing) writes the next only once the program took the last, and never
// piles up keys a program would take for a paste. False when it cannot be
// read: the console closed, or no probe.
func (p *winPTY) Canonical() bool {
	p.mu.Lock()
	probe := p.probeLocked()
	p.mu.Unlock()
	if probe == nil {
		return false
	}
	lineInput, queued, err := probe.Reading()
	if err != nil {
		p.probeEnded(probe, err)
		return false
	}
	return lineInput || queued
}

// probeEnded drops probe, which ended with err: the next Canonical starts
// another, once; after a second end there is none, and typing no longer
// waits for the program to read (logged, with why).
func (p *winPTY) probeEnded(probe *platform.ConsoleProbe, err error) {
	probe.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.probe != probe {
		return // Close took it
	}
	p.probe = nil
	if !p.restarted {
		p.restarted = true
		slog.Warn("term: the console probe ended, another is started", "pid", p.root, "err", err)
		return
	}
	p.noProbe = true
	slog.Warn("term: the console probe ended again: typing no longer waits for the program to read", "pid", p.root, "err", err)
}

// probeLocked is the console's probe, started the first time; nil when it
// cannot start. mu is held.
func (p *winPTY) probeLocked() *platform.ConsoleProbe {
	if p.probe != nil || p.noProbe {
		return p.probe
	}
	exe, err := selfexe.Path()
	if err != nil {
		p.noProbe = true
		slog.Warn("term: no console probe: typing does not wait for the program to read", "pid", p.root, "err", err)
		return nil
	}
	probe, err := platform.StartConsoleProbe(exec.Command(exe, ConsoleProbeCommand, "--pid", strconv.Itoa(p.root)))
	if err != nil {
		p.noProbe = true
		slog.Warn("term: no console probe: typing does not wait for the program to read", "pid", p.root, "err", err)
		return nil
	}
	p.probe = probe
	return probe
}
