// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"

	"github.com/coder/websocket"
)

// A session's `codex app-server` listens on a WebSocket on the loopback
// (`--listen ws://127.0.0.1:0`: a port of the system's choosing, read from
// the line the server prints on stderr), so that the agent terminal,
// `codex resume --remote ws://127.0.0.1:<port>`, joins the server the
// engine drives: a server takes one --listen only, and its stdio cannot
// be shared. Each message is a text frame (jsonrpc.WSStream).
//
// Every process of the machine can reach the port, so every connection
// must carry the session's capability token (`--ws-auth capability-token`;
// without it, or with another, the server answers HTTP 401): 256 random
// bits made for the session and kept in the engine's memory. The server
// gets only its SHA-256 (`--ws-token-sha256`, on its command line); the
// TUI gets the token in its own environment (tokenEnv, read with
// `--remote-auth-token-env`), never the server's, so the commands the
// server runs for the agent never see it.

const (
	// listenURL is --listen's value: the loopback, any free port.
	listenURL = "ws://127.0.0.1:0"
	// tokenEnv is the variable that carries the token to the TUI only.
	tokenEnv = "KOECODE_CODEX_REMOTE_TOKEN" //nolint:gosec // G101: a variable's name, not a credential
)

// listening is the server's line on stderr that names its address
// (agentkit.ServerOptions.Listening): only the loopback is taken.
var listening = regexp.MustCompile(`listening on: (ws://127\.0\.0\.1:[0-9]{1,5})\b`)

// endpoint is a session's server on the loopback: its token and its
// address once it listens.
type endpoint struct {
	token string
	url   string
}

// newEndpoint makes a session's token.
func newEndpoint() (*endpoint, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("cannot make the Codex server's token: %w", err)
	}
	return &endpoint{token: hex.EncodeToString(b)}, nil
}

// args are the server's arguments to listen: the token's digest only.
func (e *endpoint) args() []string {
	sum := sha256.Sum256([]byte(e.token))
	return []string{"--listen", listenURL, "--ws-auth", "capability-token", "--ws-token-sha256", hex.EncodeToString(sum[:])}
}

// header is what a connection to the server carries: the token.
func (e *endpoint) header() http.Header {
	return http.Header{"Authorization": {"Bearer " + e.token}}
}

// dial opens the WebSocket to the server with the token. ctx bounds the
// handshake only.
func (e *endpoint) dial(ctx context.Context) (*websocket.Conn, error) {
	c, _, err := websocket.Dial(ctx, e.url, &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: &http.Transport{Proxy: nil}},
		HTTPHeader: e.header(),
	})
	if err != nil {
		return nil, fmt.Errorf("cannot connect to the Codex server: %w", err)
	}
	// The JSON-RPC connection bounds a message (it drops one that is too
	// long, as on stdio); jsonrpc.WSStream streams each frame to it.
	c.SetReadLimit(-1)
	return c, nil
}

// tuiEnv is env with the token for the TUI (tokenEnv).
func (e *endpoint) tuiEnv(env []string) []string {
	return append(env[:len(env):len(env)], tokenEnv+"="+e.token)
}
