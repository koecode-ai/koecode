// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package jsonrpc

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/coder/websocket"
)

// WSStream is a WebSocket as the lines a Conn reads and writes (an agent
// server that speaks JSON-RPC over WebSocket, as Codex's on a socket):
// each frame read is a line, each line written a text frame. ctx lives as
// long as the connection; ending it closes the connection.
type WSStream struct {
	c   *websocket.Conn
	ctx context.Context
	r   io.Reader // the frame being read, nil between frames
	eol bool      // the frame read ended: its line's end is owed
}

// NewWSStream is c as a stream; ctx lives as long as the connection.
func NewWSStream(ctx context.Context, c *websocket.Conn) *WSStream { return &WSStream{c: c, ctx: ctx} }

// Read implements io.Reader. A normal close is the end of the input.
func (s *WSStream) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if s.eol {
			s.eol = false
			p[0] = '\n'
			return 1, nil
		}
		if s.r == nil {
			_, r, err := s.c.Reader(s.ctx)
			if err != nil {
				if websocket.CloseStatus(err) == websocket.StatusNormalClosure || errors.Is(err, io.EOF) {
					return 0, io.EOF
				}
				return 0, err
			}
			s.r = r
		}
		n, err := s.r.Read(p)
		if errors.Is(err, io.EOF) {
			s.r, s.eol = nil, true
			err = nil
		}
		if n > 0 || err != nil {
			return n, err
		}
	}
}

// Write implements io.Writer: p is one message (a Conn writes each whole,
// with its line's end), sent as one text frame.
func (s *WSStream) Write(p []byte) (int, error) {
	if err := s.c.Write(s.ctx, websocket.MessageText, bytes.TrimRight(p, "\r\n")); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close closes the WebSocket, normally.
func (s *WSStream) Close() error { return s.c.Close(websocket.StatusNormalClosure, "") }

// Drop ends the connection at once, without the closing handshake (a
// client that died).
func (s *WSStream) Drop() error { return s.c.CloseNow() }
