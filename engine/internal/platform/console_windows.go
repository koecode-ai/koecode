// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"sync"

	"golang.org/x/sys/windows"
)

// ErrConsoleClosed is returned for a resize of a console that was hung up.
var ErrConsoleClosed = errors.New("platform: the console was closed")

// Console is a pseudoconsole (ConPTY): Windows' terminal for a process tree
// (TreeSpec.Console). What the programs attached to it write is read from
// it, as a terminal's output with its escape sequences, and what is
// written to it is their input, as typed keys (a 0x03 is Ctrl+C).
//
// Its I/O is synchronous, as ConPTY's: a reader blocks in its Read until
// output comes, or until the console is hung up and the read gets EOF.
type Console struct {
	in  *os.File // the write end of the console's input
	out *os.File // the read end of its output

	mu         sync.Mutex
	h          windows.Handle // 0 once hung up
	cols, rows uint16
	closeOnce  sync.Once
}

// NewConsole makes a pseudoconsole of cols×rows.
func NewConsole(cols, rows uint16) (*Console, error) {
	inR, inW, err := unbufferedPipe()
	if err != nil {
		return nil, err
	}
	var outR, outW windows.Handle
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return nil, err
	}
	var h windows.Handle
	err = windows.CreatePseudoConsole(windows.Coord{X: int16(cols), Y: int16(rows)}, inR, outW, 0, &h)
	// The console keeps its own copies of its ends of the pipes.
	windows.CloseHandle(inR)
	windows.CloseHandle(outW)
	if err != nil {
		windows.CloseHandle(inW)
		windows.CloseHandle(outR)
		return nil, err
	}
	return &Console{
		in:   os.NewFile(uintptr(inW), "conpty-in"),
		out:  os.NewFile(uintptr(outR), "conpty-out"),
		h:    h,
		cols: cols,
		rows: rows,
	}, nil
}

// Read reads the console's output; EOF once it was hung up and its output
// was read to the end.
func (c *Console) Read(b []byte) (int, error) { return c.out.Read(b) }

// Write writes the console's input. It returns once the console has read
// all of b, which it turns at once into input events (keys) of its input
// queue: what a program has not read yet is then in that queue, where
// ConsoleProbe sees it, and nowhere else.
func (c *Console) Write(b []byte) (int, error) { return c.in.Write(b) }

// unbufferedPipe is the pipe of a console's input: a named pipe of its
// own, whose server end is the read end, with no buffer at all, so that a
// write returns only once the reader has read every byte of it (measured
// on Windows 11: with nobody reading, a write waits; with half read, it
// still waits). An anonymous pipe's buffer would hide, for a moment, what
// the console has not taken yet; and the read end, which the console reads
// synchronously, cannot be peeked by anyone else while it reads (the same
// file object).
func unbufferedPipe() (r, w windows.Handle, err error) {
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return 0, 0, err
	}
	name, err := windows.UTF16PtrFromString(pipePrefix + "koecode-conin-" + hex.EncodeToString(id[:]))
	if err != nil {
		return 0, 0, err
	}
	r, err = windows.CreateNamedPipe(name,
		windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		1, 0, 0, 0, nil)
	if err != nil {
		return 0, 0, err
	}
	w, err = windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		windows.CloseHandle(r)
		return 0, 0, err
	}
	return r, w, nil
}

// Resize sets the console's size: its programs get a
// WINDOW_BUFFER_SIZE_EVENT, Windows' SIGWINCH.
func (c *Console) Resize(cols, rows uint16) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.h == 0 {
		return ErrConsoleClosed
	}
	if err := windows.ResizePseudoConsole(c.h, windows.Coord{X: int16(cols), Y: int16(rows)}); err != nil {
		return err
	}
	c.cols, c.rows = cols, rows
	return nil
}

// Size is the console's current size.
func (c *Console) Size() (cols, rows uint16) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cols, c.rows
}

// Hangup closes the pseudoconsole, as closing a terminal's window does:
// every process attached to it gets CTRL_CLOSE_EVENT, Windows' SIGHUP,
// and its output ends (EOF) once read. The pipes stay open until Close.
// Calling it again does nothing.
func (c *Console) Hangup() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.h != 0 {
		windows.ClosePseudoConsole(c.h)
		c.h = 0
	}
}

// Close hangs the console up and closes its pipes, in that order: a pipe
// closed first could leave the console waiting on it. It is safe to call
// more than once.
func (c *Console) Close() error {
	c.Hangup()
	var err error
	c.closeOnce.Do(func() {
		err = errors.Join(c.in.Close(), c.out.Close())
	})
	return err
}
