// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcp

import (
	"context"
	"sync"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/wire/koewire"
)

// dialTimeout bounds the connection to the engine (the socket is local).
const dialTimeout = 5 * time.Second

// DialError is a call that found no engine: nothing was run.
type DialError struct {
	Err error
}

func (e *DialError) Error() string { return "cannot reach the KoeCode engine: " + e.Err.Error() }
func (e *DialError) Unwrap() error { return e.Err }

// SocketEngine is the engine on its local Unix socket, with one KoeWire
// connection kept open between calls. A connection that ended is replaced on
// the next call, so the tools work again once the engine is back.
type SocketEngine struct {
	// Socket is the engine's local socket.
	Socket string
	// Version goes in hello.client.app_version.
	Version string

	mu   sync.Mutex
	conn *client.Conn
}

// Call runs tool in the engine (mcp.call).
func (e *SocketEngine) Call(ctx context.Context, tool string, args map[string]any) (*koewire.McpCallResult, error) {
	c, err := e.connect(ctx)
	if err != nil {
		return nil, &DialError{Err: err}
	}
	return client.Call(ctx, c, koewire.RPCMcpCall, &koewire.McpCallParams{Tool: tool, Arguments: args})
}

// connect is the open connection, or a new one.
func (e *SocketEngine) connect(ctx context.Context) (*client.Conn, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.conn != nil {
		select {
		case <-e.conn.Done():
			_ = e.conn.Close()
			e.conn = nil
		default:
			return e.conn, nil
		}
	}
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	c, err := client.Dial(dctx, client.Options{
		Socket:     e.Socket,
		DeviceName: "koecode mcp",
		AppVersion: e.Version,
	})
	if err != nil {
		return nil, err
	}
	// Only calls go on this connection: whatever else the engine sends is
	// dropped as it comes.
	go func() { //nolint:gosec // the drain lives as long as the connection, not the call
		for {
			if _, err := c.Next(context.Background()); err != nil {
				return
			}
		}
	}()
	e.conn = c
	return c, nil
}

// Close closes the connection, if any.
func (e *SocketEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.conn == nil {
		return nil
	}
	err := e.conn.Close()
	e.conn = nil
	return err
}
