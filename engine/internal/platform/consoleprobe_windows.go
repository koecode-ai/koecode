// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	"golang.org/x/sys/windows"
)

// The console probe tells whether the program in a pseudoconsole reads its
// input now, which the termios tells on Unix. In Windows' console nothing
// written early is lost: it waits in the console's input queue, and a
// program that starts reading takes all of it at once. Claude Code puts
// its console in raw mode about 90 ms after it starts, long before its
// input box reads, and takes what waited in the queue for a paste.
// So «it reads» is two facts of
// the console: its input is not in line mode (ENABLE_LINE_INPUT, Unix's
// canonical mode) and nothing waits in its queue.
//
// Both are read through CONIN$, which only a process attached to the
// console can open. The engine is attached to no pseudoconsole, and a
// process can be attached to one console at most, so a small process of
// the engine's own binary does it, one per console the engine types into:
// it attaches to the console of the program (AttachConsole), and answers
// each byte the engine writes to its stdin with a byte of what it reads
// now.

// The bits of a probe's answer.
const (
	// probeLineInput: the console's input is in line mode.
	probeLineInput = 1 << 0
	// probeQueued: input events wait in the console's queue, not read yet.
	probeQueued = 1 << 1
)

// RunConsoleProbe is the probe's process: attached to the console of the
// process pid, it answers each byte it reads from in with a byte written to
// out, the console's input mode and queue as they are then. It ends with
// nil when in ends; a console closed ends it as any program attached to it
// (CTRL_CLOSE_EVENT). It ignores Ctrl+C, which a console sends to every
// process attached to it.
func RunConsoleProbe(pid int, in io.Reader, out io.Writer) error {
	// Started without a window, it has a console of its own to leave.
	_, _, _ = procFreeConsole.Call()
	if r, _, err := procAttachConsole.Call(uintptr(uint32(pid))); r == 0 {
		return fmt.Errorf("attach to the console of process %d: %w", pid, err)
	}
	_, _, _ = procSetConsoleCtrlHandler.Call(0, 1)
	name, err := windows.UTF16PtrFromString("CONIN$")
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return fmt.Errorf("the console's input: %w", err)
	}
	defer windows.CloseHandle(h)
	ask := make([]byte, 1)
	for {
		if _, err := io.ReadFull(in, ask); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var mode, queued uint32
		if err := windows.GetConsoleMode(h, &mode); err != nil {
			return fmt.Errorf("the console's input mode: %w", err)
		}
		if err := windows.GetNumberOfConsoleInputEvents(h, &queued); err != nil {
			return fmt.Errorf("the console's input queue: %w", err)
		}
		var answer byte
		if mode&windows.ENABLE_LINE_INPUT != 0 {
			answer |= probeLineInput
		}
		if queued > 0 {
			answer |= probeQueued
		}
		if _, err := out.Write([]byte{answer}); err != nil {
			return err
		}
	}
}

// ConsoleProbe is the engine's end of a probe's process (RunConsoleProbe).
type ConsoleProbe struct {
	mu     sync.Mutex
	tree   *ProcTree
	ask    *os.File // the probe's stdin
	read   *os.File // its stdout
	closed sync.Once
}

// StartConsoleProbe starts cmd, which runs RunConsoleProbe, as a tree of
// its own, whose job ends it with the engine. cmd's stdin and stdout are
// the probe's; its stderr is left as the caller set it.
func StartConsoleProbe(cmd *exec.Cmd) (*ConsoleProbe, error) {
	askR, askW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	readR, readW, err := os.Pipe()
	if err != nil {
		askR.Close()
		askW.Close()
		return nil, err
	}
	cmd.Stdin, cmd.Stdout = askR, readW
	tree, err := StartTree(cmd, TreeSpec{}, nil)
	// The probe has its own copies of its ends.
	askR.Close()
	readW.Close()
	if err != nil {
		askW.Close()
		readR.Close()
		return nil, err
	}
	go func() { _ = cmd.Wait() }()
	return &ConsoleProbe{tree: tree, ask: askW, read: readR}, nil
}

// Reading asks the probe what the console's input is now: lineInput, in
// line mode; queued, input not read yet. An error is a probe that ended
// (the console was closed, or it could not attach to it).
func (p *ConsoleProbe) Reading() (lineInput, queued bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.ask.Write([]byte{0}); err != nil {
		return false, false, err
	}
	answer := make([]byte, 1)
	if _, err := io.ReadFull(p.read, answer); err != nil {
		return false, false, err
	}
	return answer[0]&probeLineInput != 0, answer[0]&probeQueued != 0, nil
}

// Close ends the probe; a Reading waiting for its answer then fails. It
// may be called again, and while Reading runs.
func (p *ConsoleProbe) Close() {
	p.closed.Do(func() {
		p.ask.Close() // the probe reads its end and ends
		p.tree.Kill()
		p.read.Close()
	})
}
