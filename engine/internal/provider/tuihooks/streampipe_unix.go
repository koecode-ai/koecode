// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package tuihooks

import (
	"fmt"
	"os"
	"sync"
	"syscall"
)

// StreamPipe is the stream's file as the engine makes it for the agent: a
// FIFO (0600) whose read end the engine holds, so the stream's end is the
// agent closing its end (ReadStream: lost when its process still runs),
// and what the agent writes never piles up in a file. The agent opens it
// for writing without blocking, which needs a reader already there; until
// the agent's first bytes come, the engine holds a write end of its own,
// so that reading before the agent opened it finds no end.
type StreamPipe struct {
	path string
	r    *os.File

	mu   sync.Mutex
	keep *os.File // the engine's write end, until the agent's first bytes
}

// OpenStreamPipe makes the FIFO at path, which must not exist, and opens
// its read end.
func OpenStreamPipe(path string) (*StreamPipe, error) {
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		return nil, fmt.Errorf("tuihooks: the stream's pipe: %w", err)
	}
	// The read end opens at once, with no writer yet; it then reads
	// blocking (a FIFO is not polled on every system).
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("tuihooks: the stream's pipe: %w", err)
	}
	kfd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err == nil {
		err = syscall.SetNonblock(fd, false)
	}
	if err != nil {
		_ = syscall.Close(fd)
		if kfd >= 0 {
			_ = syscall.Close(kfd)
		}
		_ = os.Remove(path)
		return nil, fmt.Errorf("tuihooks: the stream's pipe: %w", err)
	}
	return &StreamPipe{path: path, r: os.NewFile(uintptr(fd), path), keep: os.NewFile(uintptr(kfd), path)}, nil
}

// Path is the FIFO's path, which the agent is told.
func (p *StreamPipe) Path() string { return p.path }

// Read reads what the agent wrote; io.EOF once the agent closed its end
// after writing, or once the pipe was closed.
func (p *StreamPipe) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.release()
	}
	return n, err
}

// release drops the engine's own write end: the agent's holds the pipe
// open from now on.
func (p *StreamPipe) release() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.keep != nil {
		_ = p.keep.Close()
		p.keep = nil
	}
}

// Close ends the reading: an agent that never wrote leaves it at its end
// at once; one that did, once its end closes (its process ended). The
// FIFO itself goes with the session's folder.
func (p *StreamPipe) Close() error {
	p.release()
	return p.r.Close()
}
