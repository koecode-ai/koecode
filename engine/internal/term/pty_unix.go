// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package term

import (
	"os"
	"os/exec"

	"github.com/creack/pty"

	"koecode.ai/engine/internal/platform"
)

// unixPTY is a PTY's master.
type unixPTY struct{ f *os.File }

// startTerminalTree starts cmd as the root of a tree, as spec says, in a
// new PTY of cols×rows, which is its controlling terminal.
func startTerminalTree(cmd *exec.Cmd, spec platform.TreeSpec, cols, rows uint16) (*platform.ProcTree, ptyConn, error) {
	var f ptyConn
	tree, err := platform.StartTree(cmd, spec, func(c *exec.Cmd) error {
		var err error
		f, err = startPTY(c, cols, rows)
		return err
	})
	if err != nil {
		if f != nil {
			_ = f.Close() // the PTY opened, the program did not start
		}
		return nil, nil, err
	}
	return tree, f, nil
}

func startPTY(cmd *exec.Cmd, cols, rows uint16) (ptyConn, error) {
	f, err := pty.StartWithAttrs(cmd, &pty.Winsize{Cols: cols, Rows: rows}, cmd.SysProcAttr)
	if err != nil {
		return nil, err
	}
	return unixPTY{f}, nil
}

func (p unixPTY) Read(b []byte) (int, error)  { return p.f.Read(b) }
func (p unixPTY) Write(b []byte) (int, error) { return p.f.Write(b) }
func (p unixPTY) Close() error                { return p.f.Close() }

func (p unixPTY) Resize(cols, rows uint16) error {
	return pty.Setsize(p.f, &pty.Winsize{Cols: cols, Rows: rows})
}

func (p unixPTY) Size() (cols, rows uint16, err error) {
	ws, err := pty.GetsizeFull(p.f)
	if err != nil {
		return 0, 0, err
	}
	return ws.Cols, ws.Rows, nil
}

// Canonical reads the termios of the master, which reports the slave's on
// both macOS and Linux, and, in raw mode, whether input written to the
// terminal waits unread (inputUnread).
func (p unixPTY) Canonical() bool {
	rc, err := p.f.SyscallConn()
	if err != nil {
		return false
	}
	canonical := false
	_ = rc.Control(func(fd uintptr) {
		var err error
		canonical, err = platform.TerminalCanonical(int(fd))
		if err == nil && !canonical {
			canonical = inputUnread(int(fd))
		}
	})
	return canonical
}

// paintsWholeScreen: a PTY passes the program's output as it is, which
// follows what the screen shows.
const paintsWholeScreen = false
