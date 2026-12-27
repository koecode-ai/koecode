// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"errors"
	"fmt"
	"io"
	"net"

	"koecode.ai/engine/internal/platform"
)

// StreamPipe is the stream's file as the engine makes it for the agent.
// Windows has no FIFO: it is a named pipe the engine serves, whose name
// comes from the session's path (platform.ListenOne: private to the
// engine's user, refusing other machines' clients, one client), and the
// agent is told that name. The agent opens it for writing as a file, and
// its one connection is the stream: its end is the agent closing its end,
// or its process ending, which closes it (ReadStream: lost when its
// process still runs). What the agent writes never piles up in a file.
type StreamPipe struct {
	l net.Listener
	// agent is the agent's connection, once Read took it; only Read uses
	// it.
	agent net.Conn
}

// OpenStreamPipe makes the pipe named after path, which must not exist,
// and waits for the agent there.
func OpenStreamPipe(path string) (*StreamPipe, error) {
	l, err := platform.ListenOne(path)
	if errors.Is(err, platform.ErrLocalInUse) {
		return nil, fmt.Errorf("tuihooks: the stream's pipe of %s exists already", path)
	}
	if err != nil {
		return nil, fmt.Errorf("tuihooks: the stream's pipe: %w", err)
	}
	return &StreamPipe{l: l}, nil
}

// Path is the pipe's name (\\.\pipe\…), which the agent is told.
func (p *StreamPipe) Path() string { return p.l.Addr().String() }

// Read reads what the agent wrote, first waiting for it to open the pipe;
// io.EOF once the agent closed its end, or once the pipe was closed before
// it came.
func (p *StreamPipe) Read(b []byte) (int, error) {
	if p.agent == nil {
		c, err := p.l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return 0, io.EOF
		}
		if err != nil {
			return 0, err
		}
		p.agent = c
	}
	n, err := p.agent.Read(b)
	if err != nil {
		_ = p.agent.Close()
	}
	return n, err
}

// Close ends the reading of an agent that never opened the pipe at once;
// one that did is read until its end closes (its process ended), as on
// Unix.
func (p *StreamPipe) Close() error { return p.l.Close() }
