// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/fakekit"
)

// peer is a client of the listener.
type peer struct {
	c *websocket.Conn
	// first is the server's first client (the engine's).
	first bool
}

// sendTimeout bounds a write to a client.
const sendTimeout = 5 * time.Second

func (p *peer) send(b []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	_ = p.c.Write(ctx, websocket.MessageText, b)
}

// listen serves clients on the loopback, as `codex app-server --listen
// ws://127.0.0.1:0 --ws-auth capability-token --ws-token-sha256 HEX`, until
// the process ends: on a free port, printed on stderr as the real server
// prints it; a client without the token whose SHA-256 is digest gets HTTP
// 401, as the real server answers.
func (s *server) listen(digest string) {
	mode := os.Getenv(script.EnvListen)
	if mode == script.ListenDie {
		fakekit.Exit(2, script.ListenDieLine)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fakekit.Exit(1, "fakecodex: cannot listen:", err)
	}
	if mode == script.ListenChatty {
		line := "fakecodex: a log line before the server listens " + strings.Repeat("·", 100) + "\n"
		for n := 0; n < script.ListenChattySize; n += len(line) {
			fmt.Fprint(os.Stderr, line)
		}
	}
	fmt.Fprintf(os.Stderr, "codex app-server (WebSockets)\n  listening on: ws://%s\n", ln.Addr())
	s.outMu.Lock()
	s.peers = map[*peer]bool{}
	s.outMu.Unlock()
	_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		sum := sha256.Sum256([]byte(token))
		if token == "" || subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(digest)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		c.SetReadLimit(-1)
		p := &peer{c: c}
		s.outMu.Lock()
		p.first = s.npeers == 0
		s.npeers++
		s.peers[p] = true
		s.outMu.Unlock()
		defer func() {
			s.outMu.Lock()
			delete(s.peers, p)
			s.outMu.Unlock()
		}()
		for {
			_, b, err := c.Read(context.Background())
			if err != nil {
				return
			}
			if mode == script.ListenDrop && p.first && bytes.Contains(b, []byte(script.ListenDropMark)) {
				_ = c.CloseNow()
				return
			}
			s.handleMu.Lock()
			s.outMu.Lock()
			s.cur = p
			s.outMu.Unlock()
			s.process(b)
			s.handleMu.Unlock()
		}
	}))
}

// sendPeers writes b to the client that asked when it is a response, to
// every client when it is a notification or a request of the server.
// outMu is held.
func (s *server) sendPeers(b []byte) {
	var m struct {
		Method string `json:"method"`
	}
	_ = json.Unmarshal(b, &m)
	if m.Method == "" {
		if s.cur != nil {
			s.cur.send(b)
		}
		return
	}
	for p := range s.peers {
		p.send(b)
	}
}
